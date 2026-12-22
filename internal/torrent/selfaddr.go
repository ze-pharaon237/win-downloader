package torrent

// Notre propre adresse : les trackers et le PEX la renvoient (IP publique + port d'écoute), la
// connexion échoue faute de retour par le routeur, et anacrolix demandait alors en boucle un hole
// punching vers nous-mêmes (journal du 2026-12-22 : 531 rendez-vous pour cette seule adresse).
// L'IP vient du champ yourip de la poignée de main étendue : chaque pair y dit l'IP d'où il nous
// voit. Retenue quand selfVotes pairs d'IP différentes donnent la même ; l'adresse (IP + port
// d'écoute) est alors passée à Client.MarkSelfAddr, ajouté par l'overlay (selfaddr_ngblays.go).

import (
	"net"
	"net/netip"
	"sync"

	"github.com/anacrolix/torrent"
	pp "github.com/anacrolix/torrent/peer_protocol"
)

const (
	selfVotes = 2  // pairs d'IP différentes qui doivent donner la même IP
	selfMaxIP = 64 // IP annoncées suivies au plus (un pair qui ment ne fait pas grossir la table)
)

// selfMarker : ce que l'overlay ajoute au client. Interface pour qu'un go build sans l'overlay
// compile quand même (l'adresse n'est alors pas écartée).
type selfMarker interface{ MarkSelfAddr(netip.AddrPort) }

type selfAddr struct {
	mu     sync.Mutex
	votes  map[netip.Addr]map[netip.Addr]struct{} // IP annoncée → IP des pairs qui l'ont annoncée
	todo   []netip.Addr                           // retenues, pas encore passées au client
	marked map[netip.Addr]bool
}

func newSelfAddr() *selfAddr {
	return &selfAddr{votes: map[netip.Addr]map[netip.Addr]struct{}{}, marked: map[netip.Addr]bool{}}
}

// hook : branché sur la poignée de main étendue (rappel unique, chaîné à un éventuel précédent).
func (s *selfAddr) hook(cc *torrent.ClientConfig) {
	prev := cc.Callbacks.ReadExtendedHandshake
	cc.Callbacks.ReadExtendedHandshake = func(pc *torrent.PeerConn, m *pp.ExtendedHandshakeMessage) {
		if prev != nil {
			prev(pc, m)
		}
		if m != nil && pc != nil && pc.RemoteAddr != nil {
			s.note(addrOf(pc.RemoteAddr), net.IP(m.YourIp))
		}
	}
}

// addrOf : IP d'une adresse de pair (invalide si illisible).
func addrOf(a interface{ String() string }) netip.Addr {
	ap, err := netip.ParseAddrPort(a.String())
	if err != nil {
		return netip.Addr{}
	}
	return ap.Addr().Unmap()
}

// note : le pair d'IP from dit nous voir depuis your. Appelé sous le verrou d'anacrolix : ne fait
// que noter.
func (s *selfAddr) note(from netip.Addr, your net.IP) {
	ip, ok := netip.AddrFromSlice(your)
	if !ok || !from.IsValid() {
		return
	}
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() || ip == from {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.marked[ip] {
		return
	}
	v := s.votes[ip]
	if v == nil {
		if len(s.votes) >= selfMaxIP {
			return
		}
		v = map[netip.Addr]struct{}{}
		s.votes[ip] = v
	}
	v[from] = struct{}{}
	if len(v) >= selfVotes {
		s.marked[ip] = true
		s.todo = append(s.todo, ip)
		delete(s.votes, ip)
	}
}

// take : IP retenues depuis le dernier appel.
func (s *selfAddr) take() []netip.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.todo
	s.todo = nil
	return t
}

// selfPatched : l'overlay qui ajoute Client.MarkSelfAddr est compilé dans l'exe.
func selfPatched(cl *torrent.Client) bool {
	_, ok := any(cl).(selfMarker)
	return ok
}
