package torrent

import (
	"net"
	"net/netip"
	"slices"
	"testing"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
)

// Notre IP n'est retenue qu'une fois annoncée par deux pairs d'IP différentes, une seule fois ;
// les annonces absurdes (vide, bouclage, l'IP du pair lui-même) sont ignorées.
func TestSelfAddrVotes(t *testing.T) {
	s := newSelfAddr()
	me := net.ParseIP("37.67.60.7")
	a, b := netip.MustParseAddr("1.2.3.4"), netip.MustParseAddr("5.6.7.8")
	s.note(a, me)
	s.note(a, me) // même pair : une seule voix
	s.note(a, nil)
	s.note(b, net.ParseIP("127.0.0.1"))
	s.note(b, net.ParseIP("5.6.7.8"))
	if got := s.take(); len(got) != 0 {
		t.Fatalf("retenue trop tôt : %v", got)
	}
	s.note(b, me.To16()) // forme IPv6 de 16 octets d'une IPv4
	if got := s.take(); !slices.Equal(got, []netip.Addr{netip.MustParseAddr("37.67.60.7")}) {
		t.Fatalf("retenues : %v", got)
	}
	s.note(netip.MustParseAddr("9.9.9.9"), me)
	if got := s.take(); len(got) != 0 {
		t.Errorf("retenue deux fois : %v", got)
	}
	for i := range selfMaxIP + 10 { // un pair qui ment ne fait pas grossir la table
		s.note(a, net.IPv4(10, 0, byte(i>>8), byte(i)))
	}
	if len(s.votes) > selfMaxIP {
		t.Errorf("%d IP suivies", len(s.votes))
	}
}

// Client.MarkSelfAddr (overlay) : l'adresse marquée n'entre plus dans la réserve du torrent, une
// autre adresse sur la même IP (autre abonné derrière une IP partagée) si.
func TestMarkSelfAddr(t *testing.T) {
	cl, err := torrent.NewClient(torrent.TestingConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	m, ok := any(cl).(selfMarker)
	if !ok {
		t.Fatal("Client.MarkSelfAddr absent : overlay non appliqué (lancer par make test)")
	}
	m.MarkSelfAddr(netip.MustParseAddrPort("37.67.60.7:10708"))
	tr, _ := cl.AddTorrentInfoHash(metainfo.Hash{1})
	peer := func(port int) torrent.PeerInfo {
		return torrent.PeerInfo{Addr: &net.TCPAddr{IP: net.ParseIP("37.67.60.7"), Port: port}}
	}
	if n := tr.AddPeers([]torrent.PeerInfo{peer(10708)}); n != 0 {
		t.Errorf("notre adresse ajoutée (%d)", n)
	}
	if n := tr.AddPeers([]torrent.PeerInfo{peer(10709)}); n != 1 {
		t.Errorf("autre port sur la même IP refusé (%d)", n)
	}
}
