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
	"os"
	"path/filepath"
	"slices"
	"time"

	"ngblays-downloader/internal/api"
	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/desktop"
	"ngblays-downloader/internal/downloader"
	"ngblays-downloader/internal/icons"
	"ngblays-downloader/internal/notify"
	"ngblays-downloader/internal/platform/assoc"
	"ngblays-downloader/internal/platform/dialog"
	"ngblays-downloader/internal/platform/instance"
	"ngblays-downloader/internal/power"
	"ngblays-downloader/internal/settings"
	"ngblays-downloader/internal/torrent"
	"ngblays-downloader/internal/update"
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
	// Relancée par une mise à jour : l'ancienne version est peut-être encore en train de se fermer
	// (elle enregistre ses listes). Sans attendre, Wails passerait la main à l'ancienne et quitterait.
	updated := update.Updated()
	if updated {
		instance.WaitGone(desktop.InstanceID, 30*time.Second)
	}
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
			// après une mise à jour, ce qu'elle a interrompu reprend, quel que soit le réglage
			ResumeOnStart: s.System.ResumeOnStart || updated, UserAgent: d.UserAgent, TorrentLinks: d.TorrentLinks}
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
	trConfig := func(s settings.Settings) torrent.Config {
		r := s.Torrents
		c := torrent.Config{Dir: r.Dir, MaxActive: r.MaxActive, AskFiles: r.AskFiles, SeedUntil: r.SeedUntil,
			SeedRatio: r.SeedRatio, Trackers: r.Trackers, TrackerLists: r.TrackerLists}
		if r.UpLimitOn {
			c.UpLimitBps = int64(r.UpLimitKiB) << 10
		}
		return c
	}
	// Moteur torrent (anacrolix) : créé au démarrage du module avec les réglages du moment, recréé
	// quand le réseau ou les réglages fins changent. Base des pièces vérifiées dans trDir.
	trDir := filepath.Join(dir, "torrents")
	// Journal détaillé (Réglages → Dev) : seulement avec onglet_dev, comme les autres réglages Dev.
	trJournal := func(s settings.Settings) string {
		if cfg.DevTab && s.Dev.TorrentJournal {
			return filepath.Join(trDir, "journaux")
		}
		return ""
	}
	trEngine := func() (torrent.Engine, error) {
		s := store.Get()
		n, u := s.Torrents.Net, s.Torrents.Tuning
		return torrent.NewEngine(torrent.EngineConfig{StateDir: trDir, Port: n.Port, UPnP: n.UPnP, UTP: n.UTP, DHT: n.DHT,
			PEX: n.PEX, LSD: n.LSD, Encryption: n.Encryption, Conns: u.Conns, PipeMiB: u.PipeMiB, DialRate: u.DialRate,
			HalfOpen: u.HalfOpen, HalfOpenTotal: u.HalfOpenTotal, DialTimeoutSec: u.DialTimeoutSec, Retry: u.Retry,
			RetryDelay: time.Duration(u.RetryDelaySec) * time.Second, RetryMaxFails: u.RetryMaxFails, LowReserve: u.LowReserve,
			JournalDir: trJournal(s)})
	}
	tr := torrent.New(trDir, trEngine, func() torrent.Config { return trConfig(store.Get()) })
	// Liens torrent reçus par le downloader (magnet, fichier .torrent) : ajoutés au module torrent.
	dl.SetTorrent(func(src string, meta []byte) (string, bool, error) {
		id, err := tr.Add(torrent.AddIn{Source: src, Torrent: meta})
		if torrent.IsExists(err) {
			return id, true, nil
		}
		return id, false, err
	})
	pw := power.New(func() power.Config {
		s := store.Get().System
		return power.Config{PreventSleep: s.PreventSleep, KeepScreenOn: s.KeepScreenOn}
	}, func() bool { return dl.Busy() || tr.Busy() })
	up := update.New(version, dir, func() update.Config {
		u := store.Get().Updates
		return update.Config{Auto: u.Auto, Interval: update.Interval(u.When), Download: u.Action == "download"}
	})
	modules := []core.Module{store, nt, dl, tr, pw, icons.New(), up}
	// Modules démarrés : l'interface ne crée que les onglets correspondants.
	names := make([]string, 0, len(modules))
	for _, m := range modules {
		names = append(names, m.Name())
	}

	ctx, cancel := context.WithCancel(context.Background())
	for _, m := range modules {
		if err := m.Start(ctx, bus); err != nil {
			dialog.Fatal(appName+" : démarrage du module "+m.Name(), err.Error())
		}
	}

	// Fichiers .torrent et liens magnet: ouverts par Windows (association) : l'enregistrement est
	// réécrit à chaque démarrage (l'exe a pu être déplacé) ; les arguments de ce lancement sont
	// ajoutés tout de suite, ceux d'une relance arrivent par OnOpen (deuxième instance).
	if store.Get().Torrents.Associate {
		if err := assoc.Set(true); err != nil {
			core.Log.Errorf("association .torrent / magnet: : %v", err)
		}
	}
	wd, _ := os.Getwd()
	go tr.Open(torrent.OpenArgs(os.Args[1:], wd))

	server := api.New(bus, version)
	server.Mount(modules...)
	if err := server.Apply(apiConfig(store.Get())); err != nil { // l'appli démarre quand même : erreur dans Réglages → API
		core.Log.Errorf("API : %v", err)
	}

	// Réglages → modules. BeforeChange peut refuser (dossier impossible à créer, port occupé).
	store.BeforeChange(func(_, n settings.Settings) error { return downloader.CheckConfig(dlConfig(n)) })
	store.BeforeChange(func(o, n settings.Settings) error {
		if o.Torrents.Dir != n.Torrents.Dir {
			return torrent.CheckConfig(trConfig(n))
		}
		return nil
	})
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
		if a, b := trConfig(o), trConfig(n); a.MaxActive != b.MaxActive || a.AskFiles != b.AskFiles ||
			a.SeedUntil != b.SeedUntil || a.SeedRatio != b.SeedRatio {
			tr.Reschedule()
		}
		if !slices.Equal(o.Torrents.Trackers, n.Torrents.Trackers) || !slices.Equal(o.Torrents.TrackerLists, n.Torrents.TrackerLists) {
			tr.TrackersChanged()
		}
		if o.Torrents.Net != n.Torrents.Net || o.Torrents.Tuning != n.Torrents.Tuning || trJournal(o) != trJournal(n) {
			go tr.RestartEngine() // quelques secondes (annonces « stopped ») : pas dans l'enregistrement des réglages
		}
		if o.Torrents.Associate != n.Torrents.Associate {
			if err := assoc.Set(n.Torrents.Associate); err != nil {
				core.Log.Errorf("association .torrent / magnet: : %v", err)
			}
		}
		if o.Dev != n.Dev {
			if err := core.Log.Configure(logConfig(n)); err != nil {
				core.Log.Errorf("journal technique : %v", err)
			}
		}
	})

	app := desktop.New(bus, desktop.Config{
		Name:      appName,
		Info:      desktop.Info{Version: version, SettingsPath: path, ConfigPath: cfg.Path, AppDir: dir, DevTab: cfg.DevTab, Modules: names},
		APIStatus: server.Status,
		Forced:    store.Forced,
		Glass:     func() settings.Glass { return store.Get().UI.Glass },
		System:    func() settings.System { return store.Get().System },
		PauseAll:  func() { dl.PauseAll(); tr.PauseAll() },
		ResumeAll: func() { dl.ResumeAll(); tr.ResumeAll() },
		// info-bulle de l'icône : téléchargements HTTP et torrents additionnés (le seed ne compte pas)
		Activity: func() desktop.Activity {
			n, got, size, bps := dl.Activity()
			tn, tgot, tsize, tbps := tr.Activity()
			return desktop.Activity{Count: n + tn, Received: got + tgot, Size: size + tsize, Speed: bps + tbps}
		},
		// Explorateur et navigateurs passent des chemins absolus ; dir (dossier de l'exe selon Wails)
		// ne sert qu'à un chemin relatif tapé à la main.
		OnOpen:        func(args []string, dir string) { tr.Open(torrent.OpenArgs(args, dir)) },
		Update:        up.State,
		InstallUpdate: up.Install,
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
	up.SetHost(update.Host{Quit: app.Quit, Hidden: app.Hidden})

	var binds []any
	for _, m := range modules {
		binds = append(binds, m.Bindings()...)
	}
	ui, _ := fs.Sub(assets, "frontend")
	if err := app.Run(ui, binds); err != nil {
		dialog.Fatal(appName, err.Error())
	}
}
