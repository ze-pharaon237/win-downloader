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
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"ngblays-downloader/internal/api"
	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/platform/assoc"
	"ngblays-downloader/internal/platform/autostart"
	"ngblays-downloader/internal/platform/backdrop"
	"ngblays-downloader/internal/platform/mainwin"
	"ngblays-downloader/internal/platform/shell"
	"ngblays-downloader/internal/platform/toast"
	"ngblays-downloader/internal/platform/tray"
	"ngblays-downloader/internal/platform/webview"
	"ngblays-downloader/internal/settings"
)

// suspendAfter : délai entre la mise en pause de la page (fenêtre réduite ou cachée) et sa
// suspension. Une fenêtre réduite puis aussitôt rouverte n'a pas à attendre le réveil de la page.
const suspendAfter = 5 * time.Second

// App ne gère que la fenêtre : cycle de vie, pont bus → interface, boîtes de dialogue natives,
// notifications Windows. Aucune méthode métier ici : chaque module expose ses propres méthodes au JS.
type App struct {
	ctx        context.Context
	bus        *core.Bus
	name       string
	info       Info
	apiStatus  func() api.Status
	unsub      func()
	onShutdown func()
	onOpen     func(args []string, dir string)
	onReady    func()
	readyOnce  sync.Once

	notifMu   sync.Mutex
	notifInit bool

	glass func() settings.Glass // réglage de transparence courant, appliqué quand la fenêtre est prête

	// Zone de notification et comportement de la fenêtre (Réglages → Système).
	sys      func() settings.System
	tray     *tray.Tray
	quitting atomic.Bool // « Quitter » demandé : la fermeture ne se transforme plus en « cacher »

	// Fenêtre réduite ou cachée : l'interface se met en veille (événement win:visible), la page
	// WebView2 est cachée puis suspendue, et les messages Go → page attendent son retour.
	winVisible     atomic.Bool
	winSig         chan struct{} // winVisible a changé : followWindow l'applique
	winStop        func()
	offscreenStart bool          // lancée cachée ou réduite : la page s'endort dès qu'elle est chargée
	page           *webview.Page // nil : la page ne peut pas être mise en pause (voir wailsWebView)
	gate           pageGate

	// Info-bulle de l'icône : calculée ici (la page peut dormir), textes fournis par l'interface.
	activity func() Activity
	update   func() (version string, ready bool)
	tipTexts atomic.Pointer[TrayTipTexts]

	done chan struct{} // fermé à l'arrêt : fin des goroutines de la fenêtre
}

// Info est ce que l'interface a besoin de savoir sur l'appli elle-même.
type Info struct {
	Version      string     `json:"version"`
	SettingsPath string     `json:"settingsPath"`
	DataPath     string     `json:"dataPath" doc:"data.db : listes, journaux des téléchargements, pièces vérifiées"`
	AppDir       string     `json:"appDir" doc:"Dossier de l'exe : réglages, données, journaux, profil WebView2"`
	DevTab       bool       `json:"devTab" doc:"dev.enabled de settings.json, lu au démarrage"`
	Modules      []string   `json:"modules" doc:"Modules démarrés (downloader, torrents…) : l'interface ne crée que leurs onglets"`
	API          api.Status `json:"api"`
	Backdrop     bool       `json:"backdrop" doc:"Windows sait appliquer les matériaux (flou, Mica) : Windows 11 22H2 ou plus récent"`
	Tray         bool       `json:"tray" doc:"Icône dans la zone de notification disponible (Windows)"`
}

const (
	EventNotifyClick = "notify:click"
	// EventShowUpdate : menu de l'icône, « Nouvelle version… » : la page ouvre Réglages → À propos.
	EventShowUpdate = "update:show"
	// EventWindowVisible : la fenêtre passe à l'écran (true) ou est réduite / cachée (false).
	EventWindowVisible = "win:visible"
)

// Config : ce que l'assemblage (main.go) fournit à la fenêtre.
type Config struct {
	Name       string // nom affiché : titre, info-bulle de l'icône
	Info       Info   // Backdrop et Tray sont remplis par New
	APIStatus  func() api.Status
	Glass      func() settings.Glass  // transparence courante
	System     func() settings.System // Réglages → Système courant
	PauseAll   func()                 // menu de l'icône
	Activity   func() Activity        // téléchargements en cours : info-bulle de l'icône
	ResumeAll  func()                 // menu de l'icône
	OnShutdown func()                 // arrêt des modules, à la fermeture de la fenêtre
	// Nouvelle version (internal/update) : version connue (vide sinon) et si elle est prête à
	// installer, pour l'info-bulle et le menu de l'icône ; InstallUpdate depuis ce menu.
	Update        func() (version string, ready bool)
	InstallUpdate func() error
	// OnOpen : l'exe relancé avec des arguments (fichier .torrent, lien magnet: ouverts par Windows)
	// alors que l'appli tourne déjà : arguments de la deuxième instance et son dossier de travail.
	OnOpen func(args []string, dir string)
	// OnReady : la page est chargée (une fois), même si la fenêtre démarre cachée. Les notifications
	// dans l'appli et Windows peuvent partir (import des anciennes données, main.go).
	OnReady func()
}

func New(bus *core.Bus, c Config) *App {
	c.Info.Backdrop, c.Info.Tray = backdrop.Supported(), tray.Supported
	a := &App{bus: bus, name: c.Name, info: c.Info, apiStatus: c.APIStatus,
		glass: c.Glass, sys: c.System, onShutdown: c.OnShutdown, onOpen: c.OnOpen, onReady: c.OnReady, activity: c.Activity,
		update: c.Update, winSig: make(chan struct{}, 1), done: make(chan struct{})}
	if tray.Supported {
		a.tray = tray.New(c.Name, tray.Actions{
			Open:      func() { a.focus(options.SecondInstanceData{}) },
			PauseAll:  c.PauseAll,
			ResumeAll: c.ResumeAll,
			Quit:      a.quitNow,
			Update:    c.Update,
			ShowUpdate: func() {
				a.focus(options.SecondInstanceData{})
				a.toPage(core.Event{Name: EventShowUpdate})
			},
			InstallUpdate: func() {
				if c.InstallUpdate == nil {
					return
				}
				if err := c.InstallUpdate(); err != nil {
					core.Log.Errorf("mise à jour depuis l'icône : %v", err)
				}
			},
		})
	}
	return a
}

// startup relaie chaque événement du bus vers le JS (runtime.EventsOn côté interface), sauf
// pendant que la page dort (pageGate).
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.unsub = a.bus.Subscribe(a.toPage)
	core.Log.Infof("fenêtre prête")
	if a.glass != nil {
		a.ApplyGlass(a.glass())
	}
	if c, invoke, err := wailsWebView(ctx); err != nil {
		core.Log.Warnf("mise en pause de la page indisponible : %v", err)
	} else if a.page, err = webview.New(c, invoke); err != nil {
		core.Log.Warnf("mise en pause de la page indisponible : %v", err)
	}
	a.watchWindow()
	go a.followWindow()
	if a.tray != nil {
		if err := a.tray.Start(); err != nil {
			core.Log.Warnf("zone de notification : %v", err)
			a.tray = nil
		} else {
			a.tray.Show(a.sys().Tray)
			go a.tipLoop()
		}
	}
}

// domReady : page chargée. Fenêtre lancée cachée ou réduite : la page s'endort tout de suite,
// aucun changement de visibilité ne viendra le déclencher.
func (a *App) domReady(context.Context) {
	if a.offscreenStart && !mainwin.Visible() {
		a.setWinVisible(false)
	}
	if a.onReady != nil {
		a.readyOnce.Do(func() { go a.onReady() })
	}
}

// toPage : message Go → page, retenu tant que la page dort.
func (a *App) toPage(e core.Event) { a.gate.send(e, a.emitNow) }

func (a *App) emitNow(e core.Event) { runtime.EventsEmit(a.ctx, e.Name, e.Data) }

// watchWindow suit la fenêtre : réduite ou cachée, puis de retour. Wails v2 ne le signale pas à
// WebView2, pour qui la page reste visible et continue de dessiner.
func (a *App) watchWindow() {
	stop, err := mainwin.Watch(a.setWinVisible)
	if err != nil {
		core.Log.Warnf("surveillance de la fenêtre : %v", err)
		return
	}
	a.winStop = stop
}

// setWinVisible note l'état et réveille followWindow. Les changements rapprochés sont regroupés :
// seul le dernier compte. Rend la main tout de suite (appelée par le thread de surveillance).
func (a *App) setWinVisible(v bool) {
	a.winVisible.Store(v)
	select {
	case a.winSig <- struct{}{}:
	default: // un signal attend déjà : il lira le dernier état
	}
}

// followWindow applique les changements, un à la fois.
//   - Réduite ou cachée : les messages Go → page sont retenus, l'interface est prévenue
//     (win:visible false : elle détruit son visualiseur), la page est cachée (WebView2 cesse de
//     dessiner), puis suspendue après suspendAfter (Windows peut récupérer sa mémoire).
//   - De retour : la page est réaffichée (et reprend), reçoit les messages retenus, puis
//     win:visible true (elle relit la liste et le journal, et redessine).
//
// Toutes les commandes passent par le thread de la fenêtre, dans l'ordre : la page reçoit
// win:visible false avant d'être cachée.
func (a *App) followWindow() {
	shown := true // état appliqué à la page
	var suspend *time.Timer
	for {
		select {
		case <-a.done:
			if suspend != nil {
				suspend.Stop()
			}
			return
		case <-a.winSig:
		}
		v := a.winVisible.Load()
		if v == shown {
			continue
		}
		shown = v
		if !v {
			a.gate.close()
			a.emitNow(core.Event{Name: EventWindowVisible, Data: false})
			if a.page != nil {
				a.page.Hide()
				suspend = time.AfterFunc(suspendAfter, a.page.Suspend)
			}
			continue
		}
		if suspend != nil {
			suspend.Stop() // déjà parti : WebView2 refuse de suspendre une page visible, ou Show la réveille
			suspend = nil
		}
		if a.page != nil {
			a.page.Show()
		}
		a.gate.open(a.emitNow)
		a.emitNow(core.Event{Name: EventWindowVisible, Data: true})
	}
}

// WindowVisible : la fenêtre est à l'écran (ni réduite ni cachée). L'interface le demande au
// démarrage, puis suit l'événement win:visible.
func (a *App) WindowVisible() bool { return mainwin.Visible() }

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

// SetTrayTipTexts : textes de l'info-bulle de l'icône, dans la langue de l'interface.
func (a *App) SetTrayTipTexts(t TrayTipTexts) { a.tipTexts.Store(&t) }

// tipLoop : info-bulle de l'icône (« 2 téléchargements · 45 % · 31,2 Mo/s »), recalculée chaque
// seconde et envoyée seulement si elle change. En Go et non dans la page : celle-ci dort quand la
// fenêtre est cachée, justement quand l'info-bulle sert.
func (a *App) tipLoop() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	last := ""
	for {
		select {
		case <-a.done:
			return
		case <-t.C:
		}
		texts := a.tipTexts.Load()
		if texts == nil || a.activity == nil {
			continue // textes pas encore reçus : l'info-bulle garde le nom de l'appli
		}
		upd := ""
		if a.update != nil {
			upd, _ = a.update()
		}
		if s := trayTip(a.name, *texts, a.activity(), upd); s != last {
			last = s
			a.tray.SetTip(s)
		}
	}
}

// Hidden : fenêtre cachée ou réduite (une mise à jour relance alors l'appli sans fenêtre).
func (a *App) Hidden() bool { return !mainwin.Visible() }

// Quit ferme vraiment l'appli, même si Réglages → Système fait cacher la fenêtre (mise à jour).
func (a *App) Quit() { a.quitNow() }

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
	close(a.done)
	if a.winStop != nil {
		a.winStop()
	}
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

// focus remet la fenêtre au premier plan ; relancé par Windows avec un .torrent ou un lien magnet:,
// l'exe passe ses arguments à la première instance (Wails), qui les ajoute (OnOpen).
func (a *App) focus(d options.SecondInstanceData) {
	if len(d.Args) > 0 && a.onOpen != nil {
		go a.onOpen(d.Args, d.WorkingDirectory)
	}
	if a.ctx != nil {
		runtime.WindowShow(a.ctx) // fenêtre cachée dans la zone de notification
		runtime.WindowUnminimise(a.ctx)
		runtime.Show(a.ctx)
	}
}

// Info : window.go.desktop.App.Info()
func (a *App) Info() Info {
	i := a.info
	i.API = a.apiStatus()
	return i
}

// AssocStatus : qui ouvre les fichiers .torrent et les liens magnet: (Réglages → Torrents).
func (a *App) AssocStatus() assoc.Status { return assoc.Get() }

// OpenDefaultApps ouvre Paramètres → Applications par défaut sur la page de l'appli.
func (a *App) OpenDefaultApps() error { return assoc.OpenDefaultApps() }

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

// PickOpenFile ouvre la boîte « Ouvrir » sur un fichier existant (ext : "torrent"…). "" si annulé.
func (a *App) PickOpenFile(title, ext string) (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: title,
		Filters: []runtime.FileFilter{{DisplayName: "*." + ext, Pattern: "*." + ext}}})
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
		ID: hex.EncodeToString(id), Title: n.Title, Body: n.Body, Data: map[string]any{"id": n.ID, "tab": n.Tab}}})
	if err != nil {
		return err
	}
	return toast.Push(n.Title, n.Body, toast.Icon(n.Kind), base64.StdEncoding.EncodeToString(payload))
}

// Clic sur une notification Windows : la fenêtre revient au premier plan sur le téléchargement concerné.
func (a *App) onNotificationClick(r runtime.NotificationResult) {
	if r.Error != nil {
		return
	}
	a.focus(options.SecondInstanceData{})
	id, _ := r.Response.UserInfo["id"].(string)
	tab, _ := r.Response.UserInfo["tab"].(string)
	// la fenêtre revient à l'instant : la page peut dormir encore, le message attendra son réveil
	a.toPage(core.Event{Name: EventNotifyClick, Data: map[string]string{"id": id, "tab": tab}})
}

// CleanupNotifications retire l'enregistrement Windows des notifications (registre HKCU, icône
// temporaire). Les notifications Windows restent désactivées jusqu'au prochain envoi.
func (a *App) CleanupNotifications() (int, error) {
	a.notifMu.Lock()
	defer a.notifMu.Unlock()
	a.notifInit = false
	return toast.RemoveRegistration()
}
