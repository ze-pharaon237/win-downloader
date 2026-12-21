// NgBlays - Downloader (ngblays-downloader) : gestionnaire de téléchargements multi-connexion pour Windows (Go + Wails + WebView2).
//
// main.go ne fait qu'assembler : ouvrir les réglages, créer le bus et les modules,
// ouvrir l'API, relier les changements de réglages aux modules, puis lancer la fenêtre
// (internal/desktop). Ajouter un module = une ligne dans la liste « modules ».
// Les appels au système (Win32, registre, Explorateur…) sont tous dans internal/platform.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"path/filepath"
	"time"

	"ngblays-downloader/internal/api"
	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/desktop"
	"ngblays-downloader/internal/downloader"
	"ngblays-downloader/internal/icons"
	"ngblays-downloader/internal/notify"
	"ngblays-downloader/internal/platform/dialog"
	"ngblays-downloader/internal/power"
	"ngblays-downloader/internal/settings"
)

// version : une seule source, info.productVersion de wails.json (X.Y.Z.W, W = numéro de build),
// lue à la compilation. Wails s'en sert aussi pour les propriétés de l'exe, et make installer pour le setup.
//
//go:embed wails.json
var wailsJSON []byte

var version = func() string {
	var c struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if json.Unmarshal(wailsJSON, &c) != nil || c.Info.ProductVersion == "" {
		panic("wails.json : info.productVersion introuvable")
	}
	return c.Info.ProductVersion
}()

// Nom affiché (titre de la fenêtre, notifications, boîtes de dialogue). En interne : ngblays-downloader.
const appName = "NgBlays - Downloader"

//go:embed all:frontend
var assets embed.FS

func main() {
	dir, err := settings.ExeDir()
	if err != nil {
		dialog.Fatal(appName, err.Error())
	}
	cfg, err := core.LoadAppConfig(filepath.Join(dir, "config.ini"))
	if err != nil {
		dialog.Fatal(appName+" : config.ini", err.Error())
	}
	path := filepath.Join(dir, "settings.json")
	store, err := settings.Open(path, cfg.Force)
	if err != nil {
		dialog.Fatal(appName+" : réglages", err.Error()+
			"\n\nL'appli range ses données à côté de l'exe : ce dossier doit être accessible en écriture.")
	}

	// Journal technique : réglages de l'onglet Dev si config.ini l'active, sinon fichier par défaut,
	// avertissements et erreurs seulement.
	logConfig := func(s settings.Settings) (string, core.Level) {
		if !cfg.DevTab {
			return settings.Initial(path).Dev.LogFile, core.LevelWarn
		}
		lv, _ := core.ParseLevel(s.Dev.LogLevel)
		return s.Dev.LogFile, lv
	}
	core.Log.Configure(logConfig(store.Get()))
	core.Log.Infof("démarrage de "+appName+" %s (onglet Dev : %v, réglages forcés : %v)", version, cfg.DevTab, store.Forced())

	dlConfig := func(s settings.Settings) downloader.Config {
		d := s.Downloads
		c := downloader.Config{Dir: d.Dir, TempDir: d.TempDir, Connections: d.Connections, Parts: d.Parts,
			MaxActive: d.MaxActive, StateFile: d.StateFile, DevTestFile: cfg.DevTab && s.Dev.TestFile,
			BufferSize: d.BufferKiB << 10, SyncBytes: int64(d.SyncMiB) << 20, SyncDelay: time.Duration(d.SyncDelaySec) * time.Second,
			CheckEvery: time.Duration(d.CheckEvery) * time.Second,
			JournalOn:  s.Journal.Enabled, JournalLevel: s.Journal.Level, JournalDir: s.Journal.Dir,
			ResumeOnStart: s.System.ResumeOnStart, UserAgent: d.UserAgent}
		if d.LimitOn {
			c.LimitBps = int64(d.LimitMBps) * 1e6
		}
		return c
	}
	apiConfig := func(s settings.Settings) api.Config {
		return api.Config{Enabled: s.API.Enabled, Addr: s.API.Addr, Token: s.API.Token, Docs: s.API.Docs}
	}
	notifyConfig := func() notify.Config {
		n := store.Get().Notify
		rules := make(map[string]notify.Rule, len(n.Events))
		for k, e := range n.Events {
			rules[k] = notify.Rule{App: e.App, System: e.System}
		}
		return notify.Config{DurationSec: n.DurationSec, Rules: rules}
	}

	bus := core.NewBus()
	dl := downloader.New(func() downloader.Config { return dlConfig(store.Get()) })
	nt := notify.New(notifyConfig)
	pw := power.New(func() power.Config {
		s := store.Get().System
		return power.Config{PreventSleep: s.PreventSleep, KeepScreenOn: s.KeepScreenOn}
	}, dl.Busy)
	modules := []core.Module{store, nt, dl, pw, icons.New()}

	ctx, cancel := context.WithCancel(context.Background())
	for _, m := range modules {
		if err := m.Start(ctx, bus); err != nil {
			dialog.Fatal(appName+" : démarrage du module "+m.Name(), err.Error())
		}
	}

	server := api.New(bus, version)
	server.Mount(modules...)
	if err := server.Apply(apiConfig(store.Get())); err != nil { // l'appli démarre quand même : erreur dans Réglages → API
		core.Log.Errorf("API : %v", err)
	}

	// Réglages → modules. BeforeChange peut refuser (dossier impossible à créer, port occupé).
	store.BeforeChange(func(_, n settings.Settings) error { return downloader.CheckConfig(dlConfig(n)) })
	store.BeforeChange(func(o, n settings.Settings) error {
		if apiConfig(o) != apiConfig(n) {
			return server.Apply(apiConfig(n))
		}
		return nil
	})
	store.AfterChange(func(o, n settings.Settings) {
		dl.Reconfigure()
		if o.Downloads.MaxActive != n.Downloads.MaxActive {
			dl.Reschedule()
		}
		if o.Downloads.StateFile != n.Downloads.StateFile {
			dl.SaveNow()
		}
		if o.Dev != n.Dev {
			if err := core.Log.Configure(logConfig(n)); err != nil {
				core.Log.Errorf("journal technique : %v", err)
			}
		}
	})

	app := desktop.New(bus, desktop.Config{
		Name:      appName,
		Info:      desktop.Info{Version: version, SettingsPath: path, ConfigPath: cfg.Path, AppDir: dir, DevTab: cfg.DevTab},
		APIStatus: server.Status,
		Forced:    store.Forced,
		Glass:     func() settings.Glass { return store.Get().UI.Glass },
		System:    func() settings.System { return store.Get().System },
		PauseAll:  func() { dl.PauseAll() },
		ResumeAll: func() { dl.ResumeAll() },
		Activity: func() desktop.Activity {
			n, got, size, bps := dl.Activity()
			return desktop.Activity{Count: n, Received: got, Size: size, Speed: bps}
		},
		OnShutdown: func() {
			cancel()
			sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer scancel()
			server.Stop()
			for i := len(modules) - 1; i >= 0; i-- {
				modules[i].Stop(sctx)
			}
		},
	})
	store.AfterChange(func(o, n settings.Settings) {
		if o.UI.Glass != n.UI.Glass {
			app.ApplyGlass(n.UI.Glass)
		}
		if o.System != n.System {
			app.ApplySystem(o.System, n.System)
			pw.Check()
		}
	})
	nt.SetSystem(app)

	var binds []any
	for _, m := range modules {
		binds = append(binds, m.Bindings()...)
	}
	ui, _ := fs.Sub(assets, "frontend")
	if err := app.Run(ui, binds); err != nil {
		dialog.Fatal(appName, err.Error())
	}
}
