package torrent

import (
	"net"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
)

func peer(port int, src torrent.PeerSource) torrent.PeerInfo {
	return torrent.PeerInfo{Addr: &net.TCPAddr{IP: net.IPv4(10, 0, 0, 1), Port: port}, Source: src}
}

// Un pair injoignable est réessayé après 1 min, puis 2 min, puis oublié au 3e échec ;
// un pair qui a été connecté est réessayé 1 min après sa déconnexion, sans compter d'échec.
func TestPeerBookRetry(t *testing.T) {
	t0 := time.Unix(1000, 0)
	b := newPeerBook(t0)
	bad, good := peer(1, torrent.PeerSourceTracker), peer(2, torrent.PeerSourceDhtGetPeers)
	in := peer(3, torrent.PeerSourceIncoming)
	key := func(p torrent.PeerInfo) string { return p.Addr.String() }

	b.observe(t0, []torrent.PeerInfo{bad, good, in}, map[string]bool{key(good): true})
	if len(b.peers) != 2 {
		t.Fatalf("%d pairs suivis, 2 attendus (entrant ignoré)", len(b.peers))
	}
	now := t0
	for fail := 1; fail <= maxFails; fail++ {
		now = now.Add(time.Second)
		b.observe(now, nil, nil) // tous deux ont disparu
		if fail == 1 {
			if e := b.peers[key(good)]; e.fails != 0 || !e.next.Equal(now.Add(retryBase)) {
				t.Fatalf("pair connecté : fails=%d next=%v", e.fails, e.next)
			}
		}
		e := b.peers[key(bad)]
		if e.fails != fail {
			t.Fatalf("échec %d : fails=%d", fail, e.fails)
		}
		if fail == maxFails {
			if !e.next.IsZero() {
				t.Fatalf("après %d échecs, le pair doit être oublié", maxFails)
			}
			break
		}
		wait := retryBase * time.Duration(fail)
		if got := b.due(now.Add(wait-time.Second), 10, nil); containsAddr(got, bad) {
			t.Fatalf("échec %d : réessayé trop tôt", fail)
		}
		now = now.Add(wait)
		if got := b.due(now, 10, nil); !containsAddr(got, bad) {
			t.Fatalf("échec %d : pas réessayé après %v", fail, wait)
		}
	}
	if got := b.due(now.Add(time.Hour), 10, nil); containsAddr(got, bad) {
		t.Fatal("pair oublié réessayé")
	}
	if b.retried == 0 {
		t.Error("compteur de remises en réserve à 0")
	}
}

func containsAddr(ps []torrent.PeerInfo, p torrent.PeerInfo) bool {
	for _, x := range ps {
		if x.Addr.String() == p.Addr.String() {
			return true
		}
	}
	return false
}

func TestIsUTP(t *testing.T) {
	for n, want := range map[string]bool{"udp4": true, "udp6": true, "udp": true, "tcp4": false, "tcp6": false, "tcp": false} {
		if isUTP(n) != want {
			t.Errorf("isUTP(%q) = %v", n, !want)
		}
	}
}

// Une IP déjà connectée (par exemple en entrant, avec un autre port) n'est pas rappelée.
func TestPeerBookSkipsConnectedIP(t *testing.T) {
	t0 := time.Unix(1000, 0)
	b := newPeerBook(t0)
	p := peer(6881, torrent.PeerSourceTracker)
	b.observe(t0, []torrent.PeerInfo{p}, nil)
	b.observe(t0.Add(time.Second), nil, nil)
	later := t0.Add(time.Hour)
	if got := b.due(later, 10, map[string]bool{"10.0.0.1": true}); len(got) != 0 {
		t.Fatalf("IP connectée rappelée : %v", got)
	}
	if got := b.due(later, 10, nil); len(got) != 1 {
		t.Fatalf("pair non rappelé une fois son IP libre : %v", got)
	}
}
