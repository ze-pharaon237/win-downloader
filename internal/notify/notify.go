// Package notify décide quoi faire des événements signalés par les modules (core.EventNotify) :
// rien, une notification dans l'appli (core.EventToast, affichée par l'interface), une notification
// Windows, ou les deux, selon les réglages de chaque événement.
//
// Les notifications Windows passent par System (fourni par la fenêtre, voir internal/desktop), initialisé
// seulement au premier envoi : tant qu'aucun événement n'est réglé sur « système », rien n'est
// écrit dans le registre Windows.
package notify

import (
	"context"

	"ngblays-downloader/internal/core"
)

// Rule : où afficher un type d'événement.
type Rule struct{ App, System bool }

// Config : relue à chaque événement (changements à chaud).
type Config struct {
	DurationSec int
	Rules       map[string]Rule
}

// System envoie une notification Windows.
type System interface {
	SendSystem(n core.Note) error
}

var levels = map[string]string{
	"done": "ok", "queueDone": "ok", "error": "error", "linkDead": "error", "apiError": "error",
	"exists": "warn", "missing": "warn", "doubtful": "warn",
	KindImported: "ok", KindImportFailed: "error",
}

// Import des données d'une ancienne version (internal/legacy, une seule fois) : toujours dans
// l'appli et dans Windows, sans réglage.
const (
	KindImport       = "import"
	KindImported     = "imported"
	KindImportFailed = "importFailed"
)

var always = map[string]bool{KindImport: true, KindImported: true, KindImportFailed: true}

type Module struct {
	cfg   func() Config
	sys   System
	emit  core.Emitter
	unsub func()
}

func New(cfg func() Config) *Module { return &Module{cfg: cfg} }

// SetSystem : appelé par la fenêtre une fois prête (avant, les notifications Windows sont ignorées).
func (m *Module) SetSystem(s System) { m.sys = s }

func (m *Module) Name() string           { return "notify" }
func (m *Module) Bindings() []any        { return nil }
func (m *Module) Routes(core.HTTP)       {}
func (m *Module) Events() map[string]any { return map[string]any{core.EventToast: core.Toast{}} }

func (m *Module) Start(ctx context.Context, emit core.Emitter) error {
	m.emit = emit
	bus, ok := emit.(*core.Bus)
	if !ok {
		return nil
	}
	ch, unsub := bus.SubscribeChan(64)
	m.unsub = unsub
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-ch:
				if n, ok := ev.Data.(core.Note); ok && ev.Name == core.EventNotify {
					m.dispatch(n)
				}
			}
		}
	}()
	return nil
}

func (m *Module) Stop(context.Context) error {
	if m.unsub != nil {
		m.unsub()
	}
	return nil
}

func (m *Module) dispatch(n core.Note) {
	c := m.cfg()
	r := c.Rules[n.Kind]
	if always[n.Kind] {
		r = Rule{App: true, System: true}
	}
	if r.App {
		lv := levels[n.Kind]
		if lv == "" {
			lv = "info"
		}
		m.emit.Emit(core.EventToast, core.Toast{Note: n, Level: lv, Duration: c.DurationSec})
	}
	if r.System && m.sys != nil {
		if err := m.sys.SendSystem(n); err != nil {
			core.Log.Warnf("notification Windows : %v", err)
		}
	}
}
