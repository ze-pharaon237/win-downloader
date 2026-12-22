package desktop

import (
	"io/fs"
	"os"
	"slices"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/logger"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/platform/autostart"
	"ngblays-downloader/internal/platform/tray"
	"ngblays-downloader/internal/settings"
	"ngblays-downloader/internal/update"
)

// InstanceID : verrou d'instance unique de Wails (voir aussi platform/instance, relance après une
// mise à jour).
const InstanceID = "ngblays-downloader-3f6c1e0a-7d2b-4c5e-9a81-2b7f4d9e6c13"

// Run ouvre la fenêtre et ne rend la main qu'à sa fermeture. assets : l'interface (index.html à la
// racine) ; bindings : les services des modules exposés au JS, en plus d'App.
func (a *App) Run(assets fs.FS, bindings []any) error {
	// Lancement avec Windows : la valeur du registre est réécrite à chaque démarrage (l'exe a pu
	// être déplacé). Lancé par Windows avec « démarrer caché » : pas de fenêtre, seulement l'icône.
	sys := a.sys()
	if sys.Autostart {
		if err := autostart.Set(true); err != nil {
			core.Log.Errorf("lancement avec Windows : %v", err)
		}
	}
	byWindows := slices.Contains(os.Args[1:], autostart.Flag)
	// Relancée par une mise à jour alors que la fenêtre était cachée ou réduite : de même.
	hide := byWindows && sys.StartHidden || slices.Contains(os.Args[1:], update.ArgHidden)
	startHidden := hide && sys.Tray && tray.Supported
	startState := options.Normal
	if hide && !startHidden {
		startState = options.Minimised // pas d'icône pour retrouver une fenêtre cachée : simplement réduite
	}
	a.offscreenStart = startHidden || startState == options.Minimised

	return wails.Run(&options.App{
		Title:     a.name,
		Width:     1280,
		Height:    840,
		MinWidth:  960,
		MinHeight: 640,
		Frameless: true,
		// Fenêtre translucide une fois pour toutes : la transparence (Réglages → Thème) se règle
		// ensuite à chaud. Sans transparence, l'interface peint simplement un fond opaque.
		BackgroundColour: &options.RGBA{R: 0, G: 0, B: 0, A: 0},
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        a.startup,
		OnShutdown:       a.shutdown,
		OnDomReady:       a.domReady,
		OnBeforeClose:    a.beforeClose,
		StartHidden:      startHidden,
		WindowStartState: startState,
		Bind:             append([]any{a}, bindings...),
		// Messages internes de Wails → journal technique (filtré par son propre niveau).
		Logger:             core.Log,
		LogLevel:           logger.TRACE,
		LogLevelProduction: logger.TRACE,
		Windows: &windows.Options{
			Theme:                windows.Dark,
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			BackdropType:         initialBackdrop(a.glass()),
			// Profil WebView2 (dossier EBWebView) à côté de l'exe, pas dans le profil Windows.
			WebviewUserDataPath: a.info.AppDir,
		},
		// Une seule instance : relancer l'exe remet simplement la fenêtre existante au premier plan.
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               InstanceID,
			OnSecondInstanceLaunch: a.focus,
		},
	})
}

// initialBackdrop : matériau de la fenêtre à sa création, en option Wails (ensuite : ApplyGlass).
func initialBackdrop(g settings.Glass) windows.BackdropType {
	if g.Enabled {
		switch g.Effect {
		case "acrylic":
			return windows.Acrylic
		case "mica":
			return windows.Mica
		case "tabbed":
			return windows.Tabbed
		}
	}
	return windows.None // sans transparence, ou transparence nette (sans matériau)
}
