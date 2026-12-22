package torrent

import (
	"errors"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
)

// La raison d'une fermeture arrive avant ou après elle ; une fermeture n'est rendue qu'au bout de
// lostWait, et seulement pour une connexion qui avait passé la poignée de main.
func TestLostTracker(t *testing.T) {
	l := newLostTracker()
	before, after, early := &torrent.PeerConn{}, &torrent.PeerConn{}, &torrent.PeerConn{}
	before.PeerID[0], after.PeerID[0], early.PeerID[0] = 1, 2, 3
	l.onAdded(before)
	l.onAdded(after)
	l.onStatus(torrent.StatusUpdatedEvent{Event: torrent.PeerDisconnected, PeerId: before.PeerID, Error: errors.New("EOF")})
	l.onStatus(torrent.StatusUpdatedEvent{Event: torrent.PeerConnected, PeerId: after.PeerID})
	l.onClosed(before)
	l.onClosed(after)
	l.onClosed(early) // jamais ajoutée
	l.onStatus(torrent.StatusUpdatedEvent{Event: torrent.PeerDisconnected, PeerId: after.PeerID, Error: errors.New("use of closed network connection")})
	now := time.Now()
	if got := l.take(now); len(got) != 0 {
		t.Fatalf("rendues avant lostWait : %d", len(got))
	}
	got := l.take(now.Add(lostWait))
	if len(got) != 2 || got[0].pc != before || got[1].pc != after {
		t.Fatalf("fermetures : %+v", got)
	}
	if got[0].reason != "EOF" || closedBy(got[0].reason) != "peer" || got[1].reason == "" || closedBy(got[1].reason) != "us" {
		t.Errorf("raisons : %q, %q", got[0].reason, got[1].reason)
	}
	if len(l.take(now.Add(time.Hour))) != 0 || len(l.added) != 0 {
		t.Error("fermetures rendues deux fois, ou connexions encore ouvertes")
	}
	// raison orpheline : oubliée au bout de reasonTTL
	l.onStatus(torrent.StatusUpdatedEvent{Event: torrent.PeerDisconnected, PeerId: early.PeerID, Error: errors.New("x")})
	l.take(time.Now().Add(reasonTTL + time.Second))
	if len(l.reasons) != 0 {
		t.Errorf("raisons gardées : %v", l.reasons)
	}
}

func TestLostRing(t *testing.T) {
	tt := &torrent.Torrent{}
	h := &anHandle{t: tt}
	for i := range lostMax + 3 {
		if !h.addLost(tt, LostPeer{Got: int64(i)}) {
			t.Fatal("refusée")
		}
	}
	if h.addLost(&torrent.Torrent{}, LostPeer{}) {
		t.Error("connexion d'un autre chargement gardée")
	}
	l := h.Lost()
	if l.Total != lostMax+3 || len(l.Peers) != lostMax || l.Peers[0].Got != lostMax+2 || l.Peers[lostMax-1].Got != 3 {
		t.Errorf("total %d, %d gardées, première %d, dernière %d", l.Total, len(l.Peers), l.Peers[0].Got, l.Peers[len(l.Peers)-1].Got)
	}
}
