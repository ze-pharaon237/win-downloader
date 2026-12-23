package torrent

// Test du correctif NgBlays de client.go (badPeerIPPort, banPeerIP) : une IPv4 bannie doit être
// reconnue quelle que soit sa forme, 4 octets ou 16 (::ffff:a.b.c.d, ce que donne net.ParseIP).
// Lancé par make test (paquet github.com/anacrolix/torrent, -run NgBlays).

import (
	"net"
	"testing"
)

func TestNgBlaysBannedIPv4StaysBanned(t *testing.T) {
	v4 := net.IPv4(203, 0, 113, 7).To4() // 4 octets
	v4in6 := net.ParseIP("203.0.113.7")  // 16 octets
	for _, tc := range []struct {
		name   string
		banned net.IP
	}{{"banni en 4 octets", v4}, {"banni en 16 octets", v4in6}} {
		t.Run(tc.name, func(t *testing.T) {
			cl := newTestingClient(t)
			tor := cl.newTorrentForTesting()
			pc := cl.newConnection(nil, newConnectionOpts{
				network:    "tcp",
				remoteAddr: &net.TCPAddr{IP: tc.banned, Port: 1234},
			})
			pc.setTorrent(tor)
			cl.lock()
			pc.providedBadData() // pièce corrompue : bannissement (smart ban)
			cl.unlock()

			cl.rLock()
			defer cl.rUnlock()
			if len(cl.badPeerIPs) != 1 {
				t.Fatalf("badPeerIPs = %v, une IP attendue", cl.badPeerIPs)
			}
			for _, ip := range []net.IP{v4, v4in6} {
				if !cl.badPeerIPPort(ip, 5678) {
					t.Errorf("badPeerIPPort(%d octets) = false : l'IP bannie passe", len(ip))
				}
			}
			// Chemin des pairs des trackers, du DHT, du PEX et du holepunch (tryIpPortFromNetAddr).
			if !cl.badPeerAddr(&net.TCPAddr{IP: v4, Port: 5678}) {
				t.Error("badPeerAddr = false : l'IP bannie passe")
			}
			if cl.badPeerIPPort(net.ParseIP("203.0.113.8"), 5678) {
				t.Error("une autre IP est vue comme bannie")
			}
		})
	}
}
