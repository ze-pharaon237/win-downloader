// Package desktop : la fenêtre Wails. Cycle de vie, pont bus → interface, boîtes de dialogue,
// notifications Windows, icône de la zone de notification. Tout ce qui touche à Wails est ici,
// et seulement ici ; aucun appel système : ceux-ci passent par internal/platform/*.
// Le JS appelle les méthodes exportées d'App sous window.go.desktop.App.
package desktop

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"ngblays-downloader/internal/api"
	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/platform/autostart"
	"ngblays-downloader/internal/platform/backdrop"
	"ngblays-downloader/internal/platform/shell"
	"ngblays-downloader/internal/platform/toast"
	"ngblays-downloader/internal/platform/tray"
	"ngblays-downloader/internal/settings"
)

// App ne gère que la fenêtre : cycle de vie, pont bus → interface, boîtes de dialogue natives,
// notifications Windows. Aucune méthode métier ici : chaque module expose ses propres méthodes au JS.
type App struct {
	ctx        context.Context
	bus        *core.Bus
	name       string
	info       Info
	apiStatus  func() api.Status
	forced     func() []string
	unsub      func()
	onShutdown func()

	notifMu   sync.Mutex
	notifInit bool

	glass func() settings.Glass // réglage de transparence courant, appliqué quand la fenêtre est prête

	// Zone de notification et comportement de la fenêtre (Réglages → Système).
	sys      func() settings.System
	tray     *tray.Tray
	quitting atomic.Bool // « Quitter » demandé : la fermeture ne se transforme plus en « cacher »
}

// Info est ce que l'interface a besoin de savoir sur l'appli elle-même.
type Info struct {
	Version      string     `json:"version"`
	SettingsPath string     `json:"settingsPath"`
	ConfigPath   string     `json:"configPath"`
	AppDir       string     `json:"appDir" doc:"Dossier de l'exe : réglages, liste, journaux, profil WebView2"`
	DevTab       bool       `json:"devTab" doc:"config.ini : onglet_dev"`
	Forced       []string   `json:"forced" doc:"Réglages imposés par config.ini ([forcer])"`
	API          api.Status `json:"api"`
	Backdrop     bool       `json:"backdrop" doc:"Windows sait appliquer les matériaux (flou, Mica) : Windows 11 22H2 ou plus récent"`
	Tray         bool       `json:"tray" doc:"Icône dans la zone de notification disponible (Windows)"`
}

const EventNotifyClick = "notify:click"

// Config : ce que l'assemblage (main.go) fournit à la fenêtre.
type Config struct {
	Name       string // nom affiché : titre, info-bulle de l'icône
	Info       Info   // Backdrop et Tray sont remplis par New
	APIStatus  func() api.Status
	Forced     func() []string        // réglages imposés par config.ini
	Glass      func() settings.Glass  // transparence courante
	System     func() settings.System // Réglages → Système courant
	PauseAll   func()                 // menu de l'icône
	ResumeAll  func()                 // menu de l'icône
	OnShutdown func()                 // arrêt des modules, à la fermeture de la fenêtre
}

func New(bus *core.Bus, c Config) *App {
	c.Info.Backdrop, c.Info.Tray = backdrop.Supported(), tray.Supported
	a := &App{bus: bus, name: c.Name, info: c.Info, apiStatus: c.APIStatus, forced: c.Forced,
		glass: c.Glass, sys: c.System, onShutdown: c.OnShutdown}
	if tray.Supported {
		a.tray = tray.New(c.Name, tray.Actions{
			Open:      func() { a.focus(options.SecondInstanceData{}) },
			PauseAll:  c.PauseAll,
			ResumeAll: c.ResumeAll,
			Quit:      a.quitNow,
		})
	}
	return a
}

// startup relaie chaque événement du bus vers le JS (runtime.EventsOn côté interface).
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.unsub = a.bus.Subscribe(func(e core.Event) { runtime.EventsEmit(ctx, e.Name, e.Data) })
	core.Log.Infof("fenêtre prête")
	if a.glass != nil {
		a.ApplyGlass(a.glass())
	}
	if a.tray != nil {
		if err := a.tray.Start(); err != nil {
			core.Log.Warnf("zone de notification : %v", err)
			a.tray = nil
		} else {
			a.tray.Show(a.sys().Tray)
		}
	}
}

// trayOn : l'icône est affichée, donc la fenêtre peut être cachée sans être perdue.
func (a *App) trayOn() bool { return a.tray != nil && a.sys != nil && a.sys().Tray }

// beforeClose (× de l'interface, Alt+F4, runtime.Quit) : cache la fenêtre au lieu de quitter si
// Réglages → Système le demande. « Quitter » dans le menu de l'icône ferme vraiment.
func (a *App) beforeClose(ctx context.Context) bool {
	if a.quitting.Load() || !a.trayOn() || !a.sys().CloseToTray {
		return false
	}
	runtime.WindowHide(ctx)
	return true
}

// ApplySystem : après un changement de Réglages → Système.
func (a *App) ApplySystem(o, n settings.System) {
	if a.tray != nil && o.Tray != n.Tray {
		a.tray.Show(n.Tray)
		if !n.Tray && a.ctx != nil { // plus d'icône : la fenêtre ne doit pas rester introuvable
			a.focus(options.SecondInstanceData{})
		}
	}
	if o.Autostart != n.Autostart {
		if err := autostart.Set(n.Autostart); err != nil {
			core.Log.Errorf("lancement avec Windows : %v", err)
		}
	}
}

// HideWindow : bouton — quand « réduire dans la zone de notification » est activé.
// Sans icône affichée, réduit simplement la fenêtre (elle resterait sinon introuvable).
func (a *App) HideWindow() {
	if a.trayOn() {
		runtime.WindowHide(a.ctx)
	} else {
		runtime.WindowMinimise(a.ctx)
	}
}

// SetTrayTexts : libellés du menu de l'icône, dans la langue de l'interface.
func (a *App) SetTrayTexts(t tray.Texts) {
	if a.tray != nil {
		a.tray.SetTexts(t)
	}
}

// SetTrayTip : info-bulle de l'icône (progression), préparée par l'interface.
func (a *App) SetTrayTip(s string) {
	if a.tray != nil {
		a.tray.SetTip(s)
	}
}

// quitNow : « Quitter » du menu de l'icône.
func (a *App) quitNow() {
	a.quitting.Store(true)
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

// ApplyGlass applique le matériau de fond de la fenêtre (flou, Mica…). Le reste de l'effet
// (opacité du fond, grain, reflet) est dessiné par l'interface.
func (a *App) ApplyGlass(g settings.Glass) {
	if err := backdrop.Set(g.Enabled, g.Effect); err != nil {
		core.Log.Warnf("transparence : %v", err)
	}
}

func (a *App) shutdown(context.Context) {
	if a.tray != nil {
		a.tray.Close()
	}
	if a.unsub != nil {
		a.unsub()
	}
	if a.onShutdown != nil {
		a.onShutdown()
	}
	core.Log.Infof("fermeture")
	core.Log.Flush()
}

func (a *App) focus(options.SecondInstanceData) {
	if a.ctx != nil {
		runtime.WindowShow(a.ctx) // fenêtre cachée dans la zone de notification
		runtime.WindowUnminimise(a.ctx)
		runtime.Show(a.ctx)
	}
}

// Info : window.go.desktop.App.Info()
func (a *App) Info() Info {
	i := a.info
	i.API, i.Forced = a.apiStatus(), a.forced()
	return i
}

// OpenAppDir ouvre le dossier de l'appli (réglages, journaux…) dans l'Explorateur.
func (a *App) OpenAppDir() error { return shell.OpenDir(a.info.AppDir) }

// PickFolder ouvre le sélecteur de dossier de Windows. "" si l'utilisateur annule.
func (a *App) PickFolder(title, current string) (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: title, DefaultDirectory: existingDir(current),
		CanCreateDirectories: true})
}

// PickFile ouvre la boîte « Enregistrer sous » (ext : "json", "log"…). "" si annulé.
func (a *App) PickFile(title, current, ext string) (string, error) {
	return runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: title, DefaultDirectory: existingDir(filepath.Dir(current)),
		DefaultFilename: filepath.Base(current), Filters: []runtime.FileFilter{{DisplayName: "*." + ext, Pattern: "*." + ext}}})
}

// existingDir : Wails refuse un dossier initial inexistant.
func existingDir(p string) string {
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		return p
	}
	return ""
}

// ---------- notifications Windows ----------

// SendSystem affiche une notification Windows. Le premier envoi enregistre l'appli auprès de
// Windows (quelques clés dans HKEY_CURRENT_USER, sans droits administrateur) : voir
// CleanupNotifications pour les retirer.
func (a *App) SendSystem(n core.Note) error {
	if a.ctx == nil {
		return errors.New("fenêtre pas encore prête")
	}
	a.notifMu.Lock()
	if !a.notifInit {
		if err := runtime.InitializeNotifications(a.ctx); err != nil {
			a.notifMu.Unlock()
			return err
		}
		runtime.OnNotificationResponse(a.ctx, a.onNotificationClick)
		a.notifInit = true
	}
	a.notifMu.Unlock()
	id := make([]byte, 8)
	rand.Read(id)
	// Même format d'arguments que Wails : le clic arrive dans onNotificationClick.
	payload, err := json.Marshal(map[string]any{"action": "DEFAULT_ACTION", "payload": runtime.NotificationOptions{
		ID: hex.EncodeToString(id), Title: n.Title, Body: n.Body, Data: map[string]any{"id": n.ID}}})
	if err != nil {
		return err
	}
	return toast.Push(n.Title, n.Body, toast.Icon(a.info.AppDir, n.Kind), base64.StdEncoding.EncodeToString(payload))
}

// Clic sur une notification Windows : la fenêtre revient au premier plan sur le téléchargement concerné.
func (a *App) onNotificationClick(r runtime.NotificationResult) {
	if r.Error != nil {
		return
	}
	a.focus(options.SecondInstanceData{})
	id, _ := r.Response.UserInfo["id"].(string)
	runtime.EventsEmit(a.ctx, EventNotifyClick, map[string]string{"id": id})
}

// CleanupNotifications retire l'enregistrement Windows des notifications (registre HKCU, icône
// temporaire). Les notifications Windows restent désactivées jusqu'au prochain envoi.
func (a *App) CleanupNotifications() (int, error) {
	a.notifMu.Lock()
	defer a.notifMu.Unlock()
	a.notifInit = false
	return toast.RemoveRegistration(a.info.AppDir)
}
