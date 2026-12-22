package torrent

import (
	"cmp"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/anacrolix/torrent"
)

// Remise en réserve des pairs (case « Relancer les pairs » de l'onglet).
//
// anacrolix retire un pair de sa réserve dès qu'il tente de le joindre et ne le réessaie jamais,
// que la connexion échoue ou qu'elle se ferme plus tard ; il ne redemande des pairs aux trackers
// qu'à l'intervalle qu'ils imposent (souvent 30 min). Sur un essaim où beaucoup de pairs sont
// injoignables par moments, la réserve se vide et le débit s'effondre.
//
// peerBook garde tous les pairs vus et fait comme libtorrent (qBittorrent) : un pair qui a échoué
// est réessayé après 1 min × nombre d'échecs, puis oublié après 3 échecs de suite ; un pair qui
// était connecté est réessayé 1 min après sa déconnexion. Quand la réserve est basse, une annonce
// aux trackers est forcée, au plus toutes les 2 minutes.
//
// Limite : la réserve est relevée une fois par seconde, un échec plus rapide n'est pas vu
// (le pair n'est alors simplement pas réessayé, comme sans la case).
const (
	retryBase       = time.Minute
	maxFails        = 3
	reannounceEvery = 2 * time.Minute
	lowReserve      = 50  // réserve en dessous de laquelle on force une annonce
	retryBatch      = 100 // pairs remis en réserve au plus par seconde
)

type bookPeer struct {
	info      torrent.PeerInfo
	present   bool      // en réserve, en connexion ou connecté au dernier relevé (ou tout juste remis)
	connected bool      // a été connecté pendant sa présence
	fails     int       // échecs de suite
	next      time.Time // réessai prévu (zéro : aucun)
}

type peerBook struct {
	// Réglages (Réglages → Torrents ; constantes ci-dessus par défaut).
	retryBase  time.Duration
	maxFails   int
	lowReserve int

	peers        map[string]*bookPeer
	lastAnnounce time.Time
	retried      int
	announces    int
	rowsAt       time.Time
	prevRows     map[*torrent.PeerConn]peerPrev
	drops        int       // connexions fermées
	lastDrops    []DropRow // dernières déconnexions de pairs qui avaient envoyé quelque chose
	dupIPs       int       // IP connectées plusieurs fois au dernier relevé
}

func newPeerBook(start time.Time) *peerBook {
	return &peerBook{peers: map[string]*bookPeer{}, lastAnnounce: start,
		retryBase: retryBase, maxFails: maxFails, lowReserve: lowReserve}
}

// peerCounts : pairs connectés par origine et par transport.
type peerCounts struct {
	in, tracker, dht, pex, other int
	utp, tcp                     int
}

// hostOf : l'IP d'une adresse « IP:port » (l'adresse telle quelle si elle n'a pas de port).
func hostOf(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}

// isUTP : anacrolix nomme le réseau d'une connexion uTP comme son socket UDP (« udp4 », « udp6 »).
func isUTP(network string) bool { return strings.Contains(network, "udp") }

func countConns(conns []*torrent.PeerConn) (n peerCounts) {
	for _, c := range conns {
		switch c.Discovery {
		case torrent.PeerSourceIncoming:
			n.in++
		case torrent.PeerSourceTracker:
			n.tracker++
		case torrent.PeerSourceDhtGetPeers, torrent.PeerSourceDhtAnnouncePeer:
			n.dht++
		case torrent.PeerSourcePex:
			n.pex++
		default:
			n.other++
		}
		if isUTP(c.Network) {
			n.utp++
		} else {
			n.tcp++
		}
	}
	return
}

// update relève la réserve (chaque seconde) ; avec retry, remet en réserve les pairs dont le
// réessai est dû tant qu'elle est sous want, et force une annonce quand elle est basse.
func (b *peerBook) update(now time.Time, t *torrent.Torrent, conns []*torrent.PeerConn, pending, want int, retry bool) {
	connected := make(map[string]bool, len(conns))
	ips := make(map[string]bool, len(conns))
	for _, c := range conns {
		if c.RemoteAddr != nil {
			connected[c.RemoteAddr.String()] = true
			ips[hostOf(c.RemoteAddr.String())] = true
		}
	}
	b.observe(now, t.KnownSwarm(), connected)
	if !retry {
		return
	}
	if due := b.due(now, min(retryBatch, want-pending), ips); len(due) > 0 {
		t.AddPeers(due)
	}
	if pending < b.lowReserve && now.Sub(b.lastAnnounce) >= reannounceEvery {
		t.Reannounce()
		b.lastAnnounce = now
		b.announces++
	}
}

// observe enregistre les pairs présents (réserve, connexion en cours, connectés) et programme le
// réessai de ceux qui viennent de disparaître.
func (b *peerBook) observe(now time.Time, swarm []torrent.PeerInfo, connected map[string]bool) {
	seen := map[string]bool{}
	for _, p := range swarm {
		// connexion entrante : l'adresse porte le port source du pair, pas son port d'écoute
		if p.Addr == nil || p.Source == torrent.PeerSourceIncoming {
			continue
		}
		k := p.Addr.String()
		seen[k] = true
		e := b.peers[k]
		if e == nil {
			e = &bookPeer{info: p}
			b.peers[k] = e
		}
		e.present, e.next = true, time.Time{}
		if connected[k] {
			e.connected, e.fails = true, 0
		}
	}
	for k, e := range b.peers {
		if seen[k] || !e.present {
			continue
		}
		// vient de quitter la réserve, la connexion en cours ou les connexions établies
		e.present = false
		if e.connected {
			e.fails, e.next = 0, now.Add(b.retryBase)
		} else if e.fails++; e.fails < b.maxFails {
			e.next = now.Add(b.retryBase * time.Duration(e.fails))
		}
		e.connected = false
	}
}

// due : au plus n pairs dont le réessai est dû, marqués présents (absents au prochain relevé =
// nouvel échec). Une IP déjà connectée n'est pas rappelée : un pair entrant apparaît avec son port
// source, et son adresse d'écoute (apprise d'un tracker) semble absente ; le rappeler ferait une
// deuxième connexion depuis notre IP, que libtorrent refuse ou remplace.
func (b *peerBook) due(now time.Time, n int, connectedIPs map[string]bool) (out []torrent.PeerInfo) {
	for _, e := range b.peers {
		if len(out) >= n {
			break
		}
		if connectedIPs[hostOf(e.info.Addr.String())] {
			continue
		}
		if !e.present && !e.next.IsZero() && !now.Before(e.next) {
			out = append(out, e.info)
			e.present, e.next = true, time.Time{}
		}
	}
	b.retried += len(out)
	return
}

// PeerRow : un pair connecté, pour la liste de l'onglet (à comparer avec qBittorrent).
type PeerRow struct {
	Addr   string  `json:"addr" doc:"IP:port de la connexion (pour un pair entrant : son port source, pas son port d'écoute)"`
	Client string  `json:"client" doc:"Logiciel annoncé par le pair (poignée de main étendue)"`
	Src    string  `json:"src" enum:"in,tracker,dht,pex,other" doc:"Origine : entrant, tracker, DHT, PEX, autre"`
	UTP    bool    `json:"utp"`
	Down   float64 `json:"down" doc:"Reçu de ce pair (utile), octets/s sur la dernière seconde"`
	Up     float64 `json:"up" doc:"Envoyé à ce pair, octets/s sur la dernière seconde"`
	Got    int64   `json:"got" doc:"Octets utiles reçus de ce pair depuis la connexion"`
	Sent   int64   `json:"sent"`
	Pct    float64 `json:"pct" doc:"Part du fichier que possède le pair (0 à 100 ; -1 avant les métadonnées)"`

	// pour le journal seulement (hors JSON de l'onglet)
	rawGot    int64   // octets de blocs reçus, utiles ou non
	wasted    int64   // blocs reçus inutiles (déjà reçus d'un autre pair, ou plus demandés)
	good, bad int64   // pièces auxquelles il a fourni des blocs : vérifiées bonnes, corrompues
	lived     float64 // secondes depuis la première fois vue connectée
}

const maxRows = 200 // les plus actifs d'abord

type peerPrev struct {
	got, sent int64
	since     time.Time // première fois vue connectée
	row       PeerRow   // dernier relevé, pour décrire la déconnexion
}

// DropRow : une connexion fermée, pour comprendre les pairs qui « disparaissent puis reviennent ».
type DropRow struct {
	Addr   string  `json:"addr"`
	Client string  `json:"client"`
	Src    string  `json:"src"`
	UTP    bool    `json:"utp"`
	Lived  float64 `json:"lived" doc:"Durée de la connexion (s)"`
	Down   float64 `json:"down" doc:"Débit reçu juste avant la fermeture"`
	Got    int64   `json:"got" doc:"Octets utiles reçus par cette connexion"`
	At     float64 `json:"at" doc:"Moment de la fermeture, en secondes depuis le début du journal"`
}

const (
	maxDrops = 30      // dernières déconnexions gardées
	dropMin  = 1 << 20 // seules celles d'un pair qui avait envoyé au moins 1 Mio sont listées
)

func srcName(s torrent.PeerSource) string {
	switch s {
	case torrent.PeerSourceIncoming:
		return "in"
	case torrent.PeerSourceTracker:
		return "tracker"
	case torrent.PeerSourceDhtGetPeers, torrent.PeerSourceDhtAnnouncePeer:
		return "dht"
	case torrent.PeerSourcePex:
		return "pex"
	}
	return "other"
}

// rows : liste des pairs connectés, débits calculés depuis le relevé précédent.
func (b *peerBook) rows(now, start time.Time, conns []*torrent.PeerConn, pieces int) []PeerRow {
	dt := now.Sub(b.rowsAt).Seconds()
	prev := b.prevRows
	b.prevRows, b.rowsAt = make(map[*torrent.PeerConn]peerPrev, len(conns)), now
	out := make([]PeerRow, 0, len(conns))
	ips := make(map[string]int, len(conns))
	for _, c := range conns {
		st := c.Stats()
		r := PeerRow{Src: srcName(c.Discovery), UTP: isUTP(c.Network),
			Got: st.BytesReadUsefulData.Int64(), Sent: st.BytesWrittenData.Int64(), Pct: -1,
			rawGot: st.BytesReadData.Int64(), wasted: st.ChunksReadWasted.Int64(),
			good: st.PiecesDirtiedGood.Int64(), bad: st.PiecesDirtiedBad.Int64()}
		if c.RemoteAddr != nil {
			r.Addr = c.RemoteAddr.String()
		}
		if v, ok := c.PeerClientName.Load().(string); ok {
			r.Client = v
		}
		if pieces > 0 {
			r.Pct = float64(st.RemotePieceCount) / float64(pieces) * 100
		}
		since := now
		if p, ok := prev[c]; ok {
			since = p.since
			if dt > 0 {
				r.Down, r.Up = float64(r.Got-p.got)/dt, float64(r.Sent-p.sent)/dt
			}
		}
		r.lived = now.Sub(since).Seconds()
		b.prevRows[c] = peerPrev{got: r.Got, sent: r.Sent, since: since, row: r}
		ips[hostOf(r.Addr)]++
		out = append(out, r)
	}
	b.dupIPs = 0
	for _, n := range ips {
		if n > 1 {
			b.dupIPs++
		}
	}
	for c, p := range prev {
		if _, ok := b.prevRows[c]; ok {
			continue
		}
		b.drops++
		if p.row.Got < dropMin {
			continue
		}
		d := DropRow{Addr: p.row.Addr, Client: p.row.Client, Src: p.row.Src, UTP: p.row.UTP, Lived: now.Sub(p.since).Seconds(),
			Down: p.row.Down, Got: p.row.Got, At: now.Sub(start).Seconds()}
		b.lastDrops = append([]DropRow{d}, b.lastDrops[:min(len(b.lastDrops), maxDrops-1)]...)
	}
	slices.SortFunc(out, func(a, b PeerRow) int {
		if c := cmp.Compare(b.Down, a.Down); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Up, a.Up); c != 0 {
			return c
		}
		return cmp.Compare(b.Got, a.Got)
	})
	return out[:min(len(out), maxRows)]
}
