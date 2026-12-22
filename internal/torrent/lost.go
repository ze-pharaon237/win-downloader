package torrent

// Pairs perdus (moteur réel) : les connexions fermées de chaque torrent, avec leur durée, ce qu'elles
// ont apporté et la raison de la fermeture.
//
// Les rappels d'anacrolix (PeerConnAdded, PeerConnClosed, StatusUpdated) arrivent sous son verrou : ils
// ne font que noter le pointeur et l'heure, sous un verrou à nous qui ne couvre jamais un appel à
// anacrolix. Lire les compteurs d'une connexion (PeerConn.Stats) prend le verrou du torrent : c'est la
// boucle du moteur qui le fait, une fois par seconde (anEngine.collectLost).
//
// La raison vient de l'événement PeerDisconnected (erreur de lecture), qui peut arriver juste avant ou
// juste après la fermeture (voir closedBy, journal.go) : une fermeture n'est lue qu'au bout de
// lostWait. Les connexions coupées par une pause ou un retrait ne sont pas gardées : le torrent n'est
// alors plus dans le client (anHandle.t a changé).

import (
	"slices"
	"sync"
	"time"

	"github.com/anacrolix/torrent"
)

const (
	lostMax   = 500              // connexions fermées gardées par torrent
	lostWait  = time.Second      // délai avant de lire une fermeture (sa raison peut arriver après)
	reasonTTL = 30 * time.Second // raison sans fermeture correspondante, oubliée ensuite
)

type closedConn struct {
	pc         *torrent.PeerConn
	t          *torrent.Torrent
	at, closed time.Time
	reason     string
}

// lostTracker : ce que notent les rappels d'anacrolix.
type lostTracker struct {
	mu      sync.Mutex
	added   map[*torrent.PeerConn]time.Time // connexions ouvertes (poignée de main passée)
	closing []closedConn                    // fermées, pas encore lues
	reasons map[torrent.PeerID]jreason      // erreur arrivée avant la fermeture
}

func newLostTracker() *lostTracker {
	return &lostTracker{added: map[*torrent.PeerConn]time.Time{}, reasons: map[torrent.PeerID]jreason{}}
}

// hook branche les rappels sur la configuration du client.
func (l *lostTracker) hook(cc *torrent.ClientConfig) {
	cc.Callbacks.PeerConnAdded = append(cc.Callbacks.PeerConnAdded, l.onAdded)
	cc.Callbacks.PeerConnClosed = l.onClosed
	cc.Callbacks.StatusUpdated = append(cc.Callbacks.StatusUpdated, l.onStatus)
}

func (l *lostTracker) onAdded(pc *torrent.PeerConn) {
	l.mu.Lock()
	l.added[pc] = time.Now()
	l.mu.Unlock()
}

func (l *lostTracker) onClosed(pc *torrent.PeerConn) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	at, ok := l.added[pc]
	if !ok { // fermée avant la fin de la poignée de main
		return
	}
	delete(l.added, pc)
	c := closedConn{pc: pc, t: pc.Torrent(), at: at, closed: now}
	if r, ok := l.reasons[pc.PeerID]; ok {
		c.reason = r.err
		delete(l.reasons, pc.PeerID)
	}
	l.closing = append(l.closing, c)
}

func (l *lostTracker) onStatus(e torrent.StatusUpdatedEvent) {
	if e.Event != torrent.PeerDisconnected || e.Error == nil {
		return
	}
	msg := e.Error.Error()
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.closing {
		if c := &l.closing[i]; c.reason == "" && c.pc.PeerID == e.PeerId {
			c.reason = msg
			return
		}
	}
	l.reasons[e.PeerId] = jreason{err: msg, at: time.Now()}
}

// take : les fermetures d'au moins lostWait, retirées de l'attente ; oublie les vieilles raisons.
func (l *lostTracker) take(now time.Time) []closedConn {
	l.mu.Lock()
	defer l.mu.Unlock()
	for id, r := range l.reasons {
		if now.Sub(r.at) > reasonTTL {
			delete(l.reasons, id)
		}
	}
	n := 0
	for n < len(l.closing) && now.Sub(l.closing[n].closed) >= lostWait {
		n++
	}
	if n == 0 {
		return nil
	}
	out := slices.Clone(l.closing[:n])
	l.closing = slices.Delete(l.closing, 0, n)
	return out
}

// lostPeer : la ligne d'une connexion fermée. Les compteurs restent lisibles après la fermeture ;
// pas la part du torrent que le pair avait (effacée à la fermeture).
func lostPeer(c closedConn) LostPeer {
	ps := c.pc.Stats()
	p := LostPeer{Src: peerSrc(c.pc.Discovery), UTP: isUTP(c.pc.Network), Got: ps.BytesReadUsefulData.Int64(),
		Sent: ps.BytesWrittenData.Int64(), Lived: finite(c.closed.Sub(c.at).Seconds(), 0),
		Closed: c.closed.Format(time.RFC3339), Reason: short(c.reason, 300), By: closedBy(c.reason)}
	if c.pc.RemoteAddr != nil {
		p.Addr = c.pc.RemoteAddr.String()
	}
	if v, ok := c.pc.PeerClientName.Load().(string); ok {
		p.Client = v
	}
	return p
}

// collectLost range les fermetures en attente dans les torrents concernés.
func (e *anEngine) collectLost(now time.Time) {
	cs := e.lost.take(now)
	if len(cs) == 0 {
		return
	}
	e.mu.Lock()
	hs := make([]*anHandle, 0, len(e.handles))
	for _, h := range e.handles {
		hs = append(hs, h)
	}
	e.mu.Unlock()
	for _, c := range cs {
		if c.t == nil {
			continue
		}
		p := lostPeer(c) // hors de nos verrous : prend celui du torrent
		for _, h := range hs {
			if h.addLost(c.t, p) {
				break
			}
		}
	}
}

// addLost garde la connexion fermée si elle appartient au chargement actuel du torrent.
func (h *anHandle) addLost(t *torrent.Torrent, p LostPeer) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.t != t {
		return false
	}
	h.lostTotal++
	h.lost = append(h.lost, p)
	if len(h.lost) > lostMax {
		h.lost = slices.Delete(h.lost, 0, len(h.lost)-lostMax)
	}
	return true
}

// Lost : les dernières connexions fermées, la plus récente d'abord.
func (h *anHandle) Lost() LostList {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := LostList{Total: h.lostTotal, Peers: make([]LostPeer, len(h.lost))}
	for i, p := range h.lost {
		out.Peers[len(h.lost)-1-i] = p
	}
	return out
}
