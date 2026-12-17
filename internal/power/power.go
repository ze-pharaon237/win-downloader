// Package power empêche la mise en veille de Windows tant qu'un téléchargement tourne
// (Réglages → Système). Rien n'est modifié dans les options d'alimentation : l'appli dépose une
// « demande d'alimentation », visible avec `powercfg /requests`, et la retire dès que tout est fini,
// en pause ou à la fermeture. Windows la retire aussi de lui-même si le processus s'arrête.
package power

import (
	"context"
	"sync"
	"time"

	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/platform/keepawake"
)

const every = 2 * time.Second // vérification de l'activité : coût négligeable

// Config : relu à chaque vérification (changements de réglages à chaud).
type Config struct {
	PreventSleep bool // empêcher la mise en veille pendant un téléchargement
	KeepScreenOn bool // et garder l'écran allumé
}

type Module struct {
	cfg  func() Config
	busy func() bool // un téléchargement tourne

	mu     sync.Mutex
	req    keepawake.Request // demande d'alimentation Windows
	system bool
	screen bool
	done   chan struct{}
}

func New(cfg func() Config, busy func() bool) *Module {
	return &Module{cfg: cfg, busy: busy, done: make(chan struct{})}
}

func (m *Module) Name() string           { return "power" }
func (m *Module) Bindings() []any        { return nil }
func (m *Module) Events() map[string]any { return nil }
func (m *Module) Routes(core.HTTP)       {}
func (m *Module) Stop(ctx context.Context) error {
	select {
	case <-m.done:
	case <-ctx.Done():
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.apply(false, false)
	m.req.Close()
	return nil
}

func (m *Module) Start(ctx context.Context, _ core.Emitter) error {
	go func() {
		defer close(m.done)
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				m.Check()
			}
		}
	}()
	return nil
}

// Check applique tout de suite l'état voulu (aussi appelé après un changement de réglages).
func (m *Module) Check() {
	c, busy := m.cfg(), m.busy()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.apply(c.PreventSleep && busy, c.PreventSleep && c.KeepScreenOn && busy)
}

// Active : la mise en veille est actuellement empêchée.
func (m *Module) Active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.system
}

func (m *Module) apply(system, screen bool) {
	if system != m.system {
		if err := m.req.Set(keepawake.System, system); err != nil {
			core.Log.Warnf("mise en veille : %v", err)
		} else {
			m.system = system
			if system {
				core.Log.Infof("mise en veille empêchée pendant le téléchargement")
			} else {
				core.Log.Infof("mise en veille de nouveau autorisée")
			}
		}
	}
	if screen != m.screen {
		if err := m.req.Set(keepawake.Display, screen); err != nil {
			core.Log.Warnf("écran allumé : %v", err)
		} else {
			m.screen = screen
		}
	}
}
