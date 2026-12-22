package torrent

// Ajout NgBlays (fichier en plus, pas un remplacement : voir la cible overlay du Makefile).
//
// Les trackers et le PEX renvoient notre propre adresse publique (IP publique + port d'écoute).
// Sans retour par le routeur (NAT loopback), la connexion échoue, anacrolix ne reconnaît jamais
// qu'il s'agit de lui-même (il le fait seulement quand la connexion aboutit, par l'ID du pair) et
// demande en boucle un hole punching vers cette adresse à tous ses pairs. MarkSelfAddr la range
// avec les adresses de soi qu'anacrolix connaît déjà : elle n'est plus ajoutée ni composée.

import (
	"net"
	"net/netip"
	"strconv"
)

// MarkSelfAddr : addr est l'adresse de ce client vue de l'extérieur. Prend le verrou du client :
// ne pas appeler depuis un rappel d'anacrolix.
func (cl *Client) MarkSelfAddr(addr netip.AddrPort) {
	if !addr.IsValid() || addr.Port() == 0 {
		return
	}
	// même clé que badPeerIPPort (net.IP.String donne la forme IPv4 d'une adresse IPv4)
	key := net.JoinHostPort(addr.Addr().Unmap().String(), strconv.Itoa(int(addr.Port())))
	cl.lock()
	defer cl.unlock()
	cl.dopplegangerAddrs[key] = struct{}{}
}
