package desktop

import (
	"slices"
	"sync"

	"ngblays-downloader/internal/core"
)

// pageGate retient les messages Go → page pendant que la fenêtre est réduite ou cachée : une
// page suspendue ne doit pas être réveillée, et ce qu'elle recevrait ne serait vu par personne.
// Seul le dernier message de chaque nom est gardé (instantanés, réglages, état de l'API…), puis
// envoyé au retour, dans l'ordre d'arrivée. La page relit de toute façon la liste et le journal
// en se réveillant : les messages partiels perdus entre-temps ne manquent pas.
type pageGate struct {
	mu      sync.Mutex
	closed  bool
	pending []core.Event
}

// send envoie e tout de suite, ou le met de côté si la page dort. emit est appelée sous le
// verrou : l'ordre des messages est préservé, y compris pendant la vidange de open.
func (g *pageGate) send(e core.Event, emit func(core.Event)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.closed {
		emit(e)
		return
	}
	g.pending = slices.DeleteFunc(g.pending, func(p core.Event) bool { return p.Name == e.Name })
	g.pending = append(g.pending, e)
}

// close : la page s'endort, les messages suivants sont retenus.
func (g *pageGate) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
}

// open : la page se réveille ; les messages retenus partent, puis le passage redevient direct.
func (g *pageGate) open(emit func(core.Event)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = false
	for _, e := range g.pending {
		emit(e)
	}
	g.pending = nil
}
