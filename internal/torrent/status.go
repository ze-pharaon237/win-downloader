package torrent

import (
	"expvar"
	"fmt"
	"reflect"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/anacrolix/torrent"
	utHolepunch "github.com/anacrolix/torrent/peer_protocol/ut-holepunch"
	"golang.org/x/time/rate"
)

// Données pour le journal qu'anacrolix ne donne pas par ses fonctions : l'état de chaque connexion
// (qui refuse d'envoyer à qui, demandes en cours…) n'apparaît que dans son rapport d'état texte
// (Client.WriteStatus), lu ici ; ses compteurs internes sont dans expvar ; ses réglages dans
// ClientConfig. Format du rapport : anacrolix v1.66.2 (peerconn.go, statusLines et writeConnStatus).

// connState : état d'une connexion d'après le rapport d'état. Âges en secondes, -1 : jamais.
type connState struct {
	AmInterested   bool    `json:"amInt"`     // nous voulons des pièces de ce pair
	AmChoking      bool    `json:"amChoke"`   // nous refusons de lui envoyer
	PeerInterested bool    `json:"peerInt"`   // il veut des pièces de nous
	PeerChoking    bool    `json:"peerChoke"` // il refuse de nous envoyer (choke)
	Flags          string  `json:"flags"`     // brut : « ic:origine,U(uTP),E/e(chiffré),v1:ic »
	Reqs           int     `json:"reqs"`      // nos demandes de blocs en cours chez lui
	Cancelled      int     `json:"cancelled"` // demandes annulées en attente de réponse
	MaxReqs        int     `json:"maxReqs"`   // plafond de demandes que nous nous fixons pour lui
	PeerMaxReqs    int     `json:"peerMaxReqs"`
	PeerReqs       int     `json:"peerReqs"` // ses demandes en attente chez nous
	LastMsg        float64 `json:"lastMsg"`
	LastHelpful    float64 `json:"lastHelpful"` // dernier bloc utile reçu
	Connected      float64 `json:"connected"`
	ITime          string  `json:"itime"` // temps cumulé où nous étions intéressés
	ETime          string  `json:"etime"` // temps cumulé où nous attendions des blocs
	Has            int     `json:"has"`   // pièces qu'il a
	ReqPieces      int     `json:"reqPieces"`
	Touched        int     `json:"touched"` // pièces auxquelles il a fourni des blocs
	GoodChunks     int64   `json:"goodChunks"`
	Chunks         int64   `json:"chunks"`
	DRKiB          float64 `json:"drKiB"` // débit de réception selon anacrolix
}

// statusSnap : rapport d'état lu. conns : par adresse distante (PeerConn.RemoteAddr).
type statusSnap struct {
	raw        string
	conns      map[string]connState
	pieces     int
	completed  int
	pieceRuns  string // états des pièces par plages (« Piece States »)
	availFreq  string // nombre de pièces par nombre de pairs qui les ont
	statusErrs int    // lignes d'état de connexion illisibles (format changé ?)
}

func clientStatus(cl *torrent.Client) string {
	var b strings.Builder
	cl.WriteStatus(&b)
	return b.String()
}

var (
	reReqq     = regexp.MustCompile(`^reqq: (\d+)\+(\d+)/\((\d+)/(\d+)\):(\d+)/(\d+), flags: (.*)$`)
	reAges     = regexp.MustCompile(`^last msg: (.+?), connected: (.+?), last helpful: (.+?), itime: (.+?), etime: (.+)$`)
	reHas      = regexp.MustCompile(`^(\d+)/(\d+) completed`)
	reTouched  = regexp.MustCompile(`(\d+) pieces touched, good chunks: (\d+)/(\d+), dr: ([0-9.]+) KiB/s`)
	reReqPiece = regexp.MustCompile(`\d+\(\d+\)`)
	rePieces   = regexp.MustCompile(`^Num Pieces: (\d+) \((\d+) completed\)`)
	reConns    = regexp.MustCompile(`^\d+ peer conns:$`)
)

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// age : « 1.23s ago » → 1.23 ; « never » → -1.
func age(s string) float64 {
	if v, err := strconv.ParseFloat(strings.TrimSuffix(s, "s ago"), 64); err == nil {
		return v
	}
	return -1
}

func parseStatus(raw string) *statusSnap {
	s := &statusSnap{raw: raw, conns: map[string]connState{}}
	var cur *connState
	addr := ""
	flush := func() {
		if cur != nil && addr != "" {
			s.conns[addr] = *cur
		}
		cur, addr = nil, ""
	}
	inConns := false
	for line := range strings.Lines(raw) {
		line = strings.TrimRight(line, "\r\n")
		if !inConns {
			switch {
			case strings.HasPrefix(line, "Num Pieces: "):
				if m := rePieces.FindStringSubmatch(line); m != nil {
					s.pieces, s.completed = atoi(m[1]), atoi(m[2])
				}
			case strings.HasPrefix(line, "Piece States: "):
				s.pieceRuns = short(strings.TrimPrefix(line, "Piece States: "), 2000)
			case strings.HasPrefix(line, "Piece availability frequency: "):
				s.availFreq = short(strings.TrimPrefix(line, "Piece availability frequency: "), 2000)
			case reConns.MatchString(line):
				inConns = true
			}
			continue
		}
		switch {
		case strings.TrimSpace(line) == "": // entre deux connexions (« ␣␣ » chez anacrolix)
		case strings.HasPrefix(line, "- "): // « - [CLOSED: ]local-distante »
			flush()
			first := strings.TrimPrefix(strings.TrimPrefix(line, "- "), "CLOSED: ")
			if i := strings.LastIndexByte(first, '-'); i >= 0 {
				addr = first[i+1:]
			}
			cur = &connState{LastMsg: -1, LastHelpful: -1, Connected: -1}
		case strings.HasPrefix(line, "  ") && cur != nil:
			parseConnLine(strings.TrimSpace(line), cur, s)
		default:
			flush()
			inConns = false // fin de la liste des connexions
		}
	}
	flush()
	return s
}

func parseConnLine(l string, c *connState, s *statusSnap) {
	switch {
	case strings.HasPrefix(l, "reqq: "):
		m := reReqq.FindStringSubmatch(l)
		if m == nil {
			s.statusErrs++
			return
		}
		c.Reqs, c.Cancelled, c.MaxReqs, c.PeerMaxReqs, c.PeerReqs = atoi(m[1]), atoi(m[2]), atoi(m[3]), atoi(m[4]), atoi(m[5])
		c.Flags = m[7]
		if parts := strings.Split(m[7], ":"); len(parts) == 3 {
			c.AmInterested, c.AmChoking = strings.Contains(parts[0], "i"), strings.Contains(parts[0], "c")
			c.PeerInterested, c.PeerChoking = strings.Contains(parts[2], "i"), strings.Contains(parts[2], "c")
		} else {
			s.statusErrs++
		}
	case strings.HasPrefix(l, "last msg: "):
		m := reAges.FindStringSubmatch(l)
		if m == nil {
			s.statusErrs++
			return
		}
		c.LastMsg, c.Connected, c.LastHelpful, c.ITime, c.ETime = age(m[1]), age(m[2]), age(m[3]), m[4], m[5]
	case strings.HasPrefix(l, "requested pieces:"):
		// anacrolix n'y met pas de fin de ligne : « requested pieces: 5(3) 7(16)12 pieces touched, … »
		rest := strings.TrimPrefix(l, "requested pieces:")
		if m := reTouched.FindStringSubmatchIndex(rest); m != nil {
			c.Touched = atoi(rest[m[2]:m[3]])
			c.GoodChunks, _ = strconv.ParseInt(rest[m[4]:m[5]], 10, 64)
			c.Chunks, _ = strconv.ParseInt(rest[m[6]:m[7]], 10, 64)
			c.DRKiB, _ = strconv.ParseFloat(rest[m[8]:m[9]], 64)
			rest = rest[:m[0]]
		} else {
			s.statusErrs++
		}
		c.ReqPieces = len(reReqPiece.FindAllString(rest, -1))
	case strings.Contains(l, " completed, "):
		if m := reHas.FindStringSubmatch(l); m != nil {
			c.Has = atoi(m[1])
		}
	}
}

// stateSummary : nombre de connexions par état, pour lire l'évolution sans parcourir la liste.
// active : plus de 10 Kio/s reçus au dernier relevé.
func stateSummary(list []PeerRow, snap *statusSnap) map[string]int {
	n := map[string]int{"conns": len(list)}
	for _, r := range list {
		st, ok := snap.conns[r.Addr]
		if !ok {
			n["unknown"]++
			continue
		}
		active := r.Down > 10<<10
		switch {
		case st.PeerChoking && !active:
			n["chokedIdle"]++ // il refuse de nous envoyer
		case st.PeerChoking:
			n["chokedActive"]++ // refus tout juste arrivé, ou blocs déjà demandés (fast extension)
		case !st.AmInterested:
			n["notInterested"]++ // il n'a rien qui nous manque
		case st.Reqs == 0:
			n["unchokedNoReqs"]++ // il accepte, mais nous ne lui demandons rien
		case active:
			n["unchokedActive"]++
		default:
			n["unchokedSlow"]++ // demandes en cours, presque rien reçu
		}
		if r.Pct >= 100 {
			n["seeds"]++
			if !st.PeerChoking {
				n["seedsUnchoked"]++
			}
		}
		n["reqs"] += st.Reqs
		n["peerReqs"] += st.PeerReqs
		if st.AmChoking {
			n["weChoke"]++
		}
		if st.PeerInterested {
			n["peerInterested"]++
		}
	}
	return n
}

// expvarInts : compteurs expvar du processus (anacrolix, uTP, DHT…), « carte.clé » pour les cartes.
// Cumulés depuis le lancement de l'appli : le journal écrit la différence sur sa durée.
func expvarInts() map[string]int64 {
	out := map[string]int64{}
	var collect func(string, expvar.Var)
	collect = func(name string, v expvar.Var) {
		switch x := v.(type) {
		case *expvar.Int:
			out[name] = x.Value()
		case *expvar.Map:
			x.Do(func(kv expvar.KeyValue) { collect(name+"."+kv.Key, kv.Value) })
		}
	}
	expvar.Do(func(kv expvar.KeyValue) { collect(kv.Key, kv.Value) })
	return out
}

func expvarDiff(before, after map[string]int64) map[string]int64 {
	d := map[string]int64{}
	for k, v := range after {
		if v != before[k] {
			d[k] = v - before[k]
		}
	}
	return d
}

// configFields : réglages simples du client (nombres, durées, booléens, textes, limiteurs).
func configFields(c *torrent.ClientConfig) map[string]any {
	out := map[string]any{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		t := v.Type()
		for i := range t.NumField() {
			f, fv := t.Field(i), v.Field(i)
			if !f.IsExported() {
				continue
			}
			if f.Anonymous && fv.Kind() == reflect.Struct {
				walk(fv)
				continue
			}
			switch x := fv.Interface().(type) {
			case time.Duration:
				out[f.Name] = x.String()
				continue
			case *rate.Limiter:
				if x != nil {
					out[f.Name] = fmt.Sprintf("%v/s, rafale %d", x.Limit(), x.Burst())
				}
				continue
			case torrent.HeaderObfuscationPolicy:
				out[f.Name] = fmt.Sprintf("%+v", x)
				continue
			}
			switch fv.Kind() {
			case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
				reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
				reflect.Float32, reflect.Float64, reflect.String:
				out[f.Name] = fv.Interface()
			case reflect.Array:
				out[f.Name] = fmt.Sprint(fv.Interface())
			}
		}
	}
	walk(reflect.ValueOf(c).Elem())
	return out
}

// hpPatched : le décodeur ut_holepunch corrigé (_overlay, voir le Makefile) est compilé dans l'exe.
func hpPatched() bool {
	var m utHolepunch.Msg
	return m.UnmarshalBinary([]byte{1, 0, 1, 2, 3, 4, 0x1a, 0xe1}) == nil
}

// depVersion : version d'un module compilé dans l'exe (« (devel) » ou "" hors build normal).
func depVersion(path string) string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, d := range bi.Deps {
		if d.Path == path {
			if d.Replace != nil {
				return d.Version + " => " + d.Replace.Path
			}
			return d.Version
		}
	}
	return ""
}
