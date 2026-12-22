package torrent

import (
	"bufio"
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/torrent"
	utHolepunch "github.com/anacrolix/torrent/peer_protocol/ut-holepunch"
	"github.com/anacrolix/torrent/tracker"

	"ngblays-downloader/internal/core"
)

// Journal détaillé des torrents (engjournal.go) : un fichier JSON Lines, pour analyser après coup ce
// que l'onglet montre trop vite. Une ligne par événement ;
// "ev" donne le type, "t" les secondes depuis le lancement.
//
//	start     réglages du moteur et du client anacrolix (cfg), versions, correctif ut_holepunch présent
//	meta      métadonnées reçues : nom, taille, pièces
//	tick      chaque seconde : progression, débits, pairs, réserve, octets sur le fil, blocs gâchés,
//	          pièces bonnes et corrompues, hachage en attente, compteurs du client (hole punching,
//	          ouvertures en cours), Go (goroutines, tas), et depuis le relevé précédent :
//	          connexions ouvertes et fermées, échecs de connexion sortante par cause (fails),
//	          réponses ut_holepunch « error » reçues (hpErr : le relais ne connaît pas la cible ;
//	          des milliers par session, comptées ici plutôt qu'une ligne hp chacune)
//	open      connexion établie : adresse, origine, transport, logiciel d'après l'ID du pair
//	close     connexion fermée : durée, octets reçus et envoyés, débit juste avant, raison, qui a fermé,
//	          blocs gâchés et pièces de ce pair, dernier état connu (st, stAge : âge de cet état en s)
//	announce  réponse d'un tracker : pairs reçus, seeds, leechers, intervalle, erreur
//	peers     toutes les 10 s : les pairs connectés avec leurs débits, octets, blocs gâchés, pièces
//	          bonnes et corrompues, et leur état d'après le rapport d'anacrolix (st : choke/interested
//	          dans les deux sens, demandes en cours, dernier bloc utile… voir connState) ; bilan par
//	          état (states) ; pièces : nombre, terminées, états par plages, disponibilité
//	hp        message reçu sur notre numéro ut_holepunch : octets bruts, taille, type, logiciel du pair,
//	          accepté ou non par le décodeur d'anacrolix (qui coupe la connexion s'il le refuse) ;
//	          les « error » acceptés ne sont que comptés (hpErr dans tick)
//	self      notre adresse publique reconnue (yourip des pairs) et écartée des pairs à contacter
//	warn      avertissement d'anacrolix
//	dbg       premier exemple complet de chaque sorte de message de débogage d'anacrolix
//	end       fermeture du moteur : mesures finales, messages de débogage d'anacrolix par fréquence,
//	          messages ut_holepunch par logiciel, type, taille et verdict, compteurs internes
//	          d'anacrolix, uTP, DHT… sur la durée du journal (expvar)
//
// À côté, <journal>-etat.txt : le rapport d'état complet d'anacrolix (Client.WriteStatus) toutes les
// 30 s et à la fin, tel quel, pour ce que le journal ne reprend pas.
//
// Les rappels d'anacrolix (open, close, échecs) arrivent sous son verrou : ils ne font qu'écrire
// dans le journal, jamais appeler anacrolix.
var peersEvery = 10 * time.Second // variable pour les tests

const (
	journalMax  = 64 << 20  // au-delà, seuls tick et end sont encore écrits
	journalHard = 256 << 20 // au-delà, plus rien (moteur réel : une session peut durer des jours)
	statusEvery = 30 * time.Second
	statusMax   = 64 << 20
)

type journal struct {
	mu    sync.Mutex
	f     *os.File
	w     *bufio.Writer
	path  string
	start time.Time
	size  int64
	err   error // première erreur d'écriture : le journal s'arrête, le moteur continue

	// depuis le dernier relevé
	opened, early int            // early : fermées sans avoir été ajoutées (poignée de main, refus)
	fails         map[string]int // échecs de connexion sortante et refus, par cause
	hpErr         int            // réponses ut_holepunch « error » acceptées

	conns   map[*torrent.PeerConn]*jconn
	reasons map[torrent.PeerID]jreason // erreur de lecture arrivée avant la fermeture
	closing []*jconn                   // fermées, en attente de leur raison jusqu'au relevé suivant
	debug   map[string]int             // messages de débogage d'anacrolix, par début de message
	hp      map[string]int             // messages ut_holepunch reçus, par logiciel, type, taille et verdict
	byPtr   map[string]*jconn          // « 0x… » : adresse de la connexion dans les messages d'anacrolix
	prev    map[*torrent.PeerConn]peerPrev
	peersAt time.Time

	state   map[string]connState // dernier état connu de chaque connexion, par adresse
	stateAt time.Time
	statusF *os.File // rapport d'état complet, à côté du journal
	statusN int64
	rawAt   time.Time
}

type jconn struct {
	pc        *torrent.PeerConn
	ih        string // empreinte du torrent ("" si inconnue)
	addr, src string
	utp       bool
	id        torrent.PeerID
	at        time.Time
	closedAt  time.Time
	reason    string
	by        string // "peer" : le pair ou le réseau a coupé ; "us" : anacrolix a coupé (voir closedBy)
	note      string // dernier message notable d'anacrolix sur cette connexion (bannie, lâchée…)
	hp        string // octets du dernier message ut_holepunch refusé par anacrolix, en hexadécimal
	ptr       string
	waited    bool
}

type jreason struct {
	err string
	at  time.Time
}

// statusPath : fichier du rapport d'état complet, à côté du journal.
func (j *journal) statusPath() string {
	return strings.TrimSuffix(j.path, ".jsonl") + "-etat.txt"
}

// statusFileName : statusPath, "" sans journal.
func (j *journal) statusFileName() string {
	if j == nil {
		return ""
	}
	return j.statusPath()
}

// openJournal : nil (sans erreur fatale) si le fichier ne peut pas être créé, le moteur tourne sans.
func openJournal(path string, start time.Time) *journal {
	f, err := os.Create(path)
	if err != nil {
		core.Log.Warnf("journal détaillé des torrents : %v", err)
		return nil
	}
	return &journal{f: f, w: bufio.NewWriterSize(f, 64<<10), path: path, start: start,
		fails: map[string]int{}, conns: map[*torrent.PeerConn]*jconn{}, reasons: map[torrent.PeerID]jreason{},
		debug: map[string]int{}, hp: map[string]int{}, byPtr: map[string]*jconn{}}
}

func (j *journal) secs(at time.Time) float64 {
	return float64(at.Sub(j.start).Milliseconds()) / 1000
}

// write ajoute une ligne ; mu tenu. always : écrite même quand le journal est plein (tick, end).
func (j *journal) write(ev string, at time.Time, always bool, fields map[string]any) {
	if j.f == nil || j.err != nil || (!always && j.size >= journalMax) || j.size >= journalHard {
		return
	}
	fields["ev"], fields["t"] = ev, j.secs(at)
	b, err := json.Marshal(fields)
	if err != nil {
		b, _ = json.Marshal(map[string]any{"ev": "error", "t": j.secs(at), "err": err.Error()})
	}
	n, err := j.w.Write(append(b, '\n'))
	j.size += int64(n)
	if err != nil {
		j.err = err
		core.Log.Warnf("journal détaillé des torrents : %v", err)
	}
}

func (j *journal) event(ev string, fields map[string]any) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.write(ev, time.Now(), true, fields)
}

func (j *journal) close() {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.f == nil {
		return
	}
	j.w.Flush()
	j.f.Close()
	j.f = nil
	if j.statusF != nil {
		j.statusF.Close()
		j.statusF = nil
	}
}

// idClient : logiciel d'après l'ID du pair, style Azureus « -qB4630- » → « qB4630 » ("" sinon).
func idClient(id torrent.PeerID) string {
	if id[0] == '-' && id[7] == '-' {
		return strings.TrimRight(string(id[1:7]), "\x00")
	}
	return ""
}

// ihOf : empreinte du torrent d'une connexion ("" avant la poignée de main, ou connexion factice).
func ihOf(pc *torrent.PeerConn) string {
	if t := pc.Torrent(); t != nil {
		return t.InfoHash().HexString()
	}
	return ""
}

// stateKey : clé de l'état d'une connexion (le même pair peut servir deux torrents).
func stateKey(ih, addr string) string { return ih + " " + addr }

// --- rappels d'anacrolix (sous son verrou) ---

func (j *journal) added(pc *torrent.PeerConn) {
	now := time.Now()
	c := &jconn{pc: pc, ih: ihOf(pc), src: srcName(pc.Discovery), utp: isUTP(pc.Network), id: pc.PeerID, at: now, ptr: fmt.Sprintf("%p", pc)}
	if pc.RemoteAddr != nil {
		c.addr = pc.RemoteAddr.String()
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.conns[pc] = c
	j.byPtr[c.ptr] = c
	j.opened++
	j.write("open", now, false, map[string]any{"ih": c.ih, "addr": c.addr, "src": c.src, "utp": c.utp, "id": idClient(c.id)})
}

func (j *journal) closed(pc *torrent.PeerConn) {
	now := time.Now()
	j.mu.Lock()
	defer j.mu.Unlock()
	c := j.conns[pc]
	if c == nil {
		j.early++
		return
	}
	delete(j.conns, pc)
	c.closedAt = now
	if r, ok := j.reasons[c.id]; ok {
		c.reason, c.by = r.err, closedBy(r.err)
		delete(j.reasons, c.id)
	}
	j.closing = append(j.closing, c)
}

// closedBy : qui a coupé, d'après la raison. L'ordre des événements ne suffit pas : la boucle de
// lecture d'anacrolix signale son erreur avant la fermeture aussi bien quand le pair coupe (EOF,
// délai dépassé) que quand anacrolix refuse ce que le pair envoie (message mal formé, PEX trop
// fréquent…) ; quand anacrolix ferme de lui-même, l'erreur de lecture vient après la fermeture.
func closedBy(reason string) string {
	switch {
	case reason == "":
		return ""
	case strings.Contains(reason, "use of closed network connection"),
		strings.Contains(reason, "aborted by the software in your host machine"): // fermeture locale (Windows)
		return "us"
	}
	for _, s := range []string{"EOF", "timed out", "timeout", "forcibly closed", "connection reset",
		"broken pipe", "wsarecv", "wsasend"} {
		if strings.Contains(reason, s) {
			return "peer" // le pair ou le réseau
		}
	}
	return "us" // anacrolix a refusé le contenu reçu
}

// status : erreur de lecture d'une connexion, avant sa fermeture ou juste après (voir closedBy).
func (j *journal) status(e torrent.StatusUpdatedEvent) {
	if e.Event != torrent.PeerDisconnected || e.Error == nil {
		return
	}
	msg := e.Error.Error()
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, c := range j.closing {
		if c.id == e.PeerId && c.reason == "" {
			c.reason, c.by = msg, closedBy(msg)
			return
		}
	}
	j.reasons[e.PeerId] = jreason{err: msg, at: time.Now()}
}

// extMsg : message d'extension reçu, avant qu'anacrolix ne le traite. Seuls ceux qui arrivent sur
// notre numéro ut_holepunch sont écrits, avec leurs octets bruts : anacrolix coupe la connexion quand
// son décodeur les refuse, et l'octet de tête montre s'il s'agit bien d'un message ut_holepunch
// (type 0 à 2) ou d'un autre message envoyé au mauvais numéro (« d » : bencode).
func (j *journal) extMsg(e torrent.PeerConnReadExtensionMessageEvent) {
	pc := e.PeerConn
	if pc == nil || pc.LocalLtepProtocolMap == nil {
		return
	}
	if name, _, err := pc.LocalLtepProtocolMap.LookupId(e.ExtensionNumber); err != nil || name != utHolepunch.ExtensionName {
		return
	}
	b := e.Payload
	var m utHolepunch.Msg
	err := m.UnmarshalBinary(b)
	typ, addrType := "vide", -1
	if len(b) > 0 {
		typ = utHolepunch.MsgType(b[0]).String()
	}
	if len(b) > 1 {
		addrType = int(b[1])
	}
	client, _ := pc.PeerClientName.Load().(string)
	f := map[string]any{"ih": ihOf(pc), "size": len(b), "hex": hex.EncodeToString(b[:min(len(b), 64)]), "msg": typ,
		"addrType": addrType, "ok": err == nil, "id": idClient(pc.PeerID), "client": client}
	if pc.RemoteAddr != nil {
		f["addr"] = pc.RemoteAddr.String()
	}
	if err != nil {
		f["err"] = err.Error()
	}
	verdict := "accepté"
	if err != nil {
		verdict = "refusé"
	}
	family := client
	if i := strings.IndexAny(family, "/ "); i > 0 {
		family = family[:i]
	}
	if family == "" {
		family = cmp.Or(idClient(pc.PeerID), "?")
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.hp[fmt.Sprintf("%s %s %do %s", family, typ, len(b), verdict)]++
	if c := j.conns[pc]; c != nil && err != nil {
		c.hp = f["hex"].(string)
	}
	if err == nil && len(b) > 0 && utHolepunch.MsgType(b[0]) == utHolepunch.Error {
		j.hpErr++ // comptée seulement (tick) : 79 % des lignes du journal du 2026-12-22
		return
	}
	j.write("hp", time.Now(), false, f)
}

// failCause : cause d'un échec de connexion sortante ou d'un refus, d'après le journal de débogage.
func failCause(msg string) (string, bool) {
	if rest, ok := strings.CutPrefix(msg, "error establishing outgoing connection to "); ok {
		_, err, _ := strings.Cut(rest, ": ")
		switch {
		case strings.Contains(err, "all initial dials failed"):
			return "dial", true // ni TCP ni uTP n'ont répondu à temps
		case strings.Contains(err, "dial limit reservation"):
			return "limit", true
		case strings.Contains(err, "header obfuscation handshake"):
			return "hs-crypto", true // poignée de main chiffrée (MSE)
		case strings.Contains(err, "bittorrent protocol handshake"):
			return "hs-bt", true
		}
		return "out:" + short(err, 60), true
	}
	if err, ok := strings.CutPrefix(msg, "error running handshook conn: "); ok {
		switch {
		case strings.Contains(err, "existing connection preferred"):
			return "dup", true // deuxième connexion vers un pair déjà connecté
		case strings.Contains(err, "don't want conn"):
			return "full", true
		case strings.HasPrefix(err, "main read loop"):
			return "", false // connexion établie puis fermée : événement close
		}
		return "conn:" + short(err, 60), true
	}
	return "", false
}

func short(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Préfixes des messages d'anacrolix : empreinte du torrent, puis connexion concernée.
var (
	msgPrefix = regexp.MustCompile(`^(?:[0-9a-f]{40}: )?(?:\*torrent\.PeerConn (0x[0-9a-f]+): )?`)
	connPtr   = regexp.MustCompile(`\*torrent\.PeerConn (0x[0-9a-f]+)`)
)

// Messages fréquents sans intérêt pour comprendre une fermeture.
var noNote = []string{"updating requests", "inited with remoteAddr", "received pex", "sending PEX", "in cooldown period",
	"peer allowed", "peer suggested piece", "peer id", "received ut_holepunch", "sent ut_holepunch"}

// debugKey : sorte d'un message de débogage : ses premiers mots, sans adresses ni nombres.
func debugKey(msg string) string {
	msg = msgPrefix.ReplaceAllString(msg, "")
	var words []string
	for _, w := range strings.Fields(msg) {
		if len(words) == 6 || strings.ContainsAny(w, "0123456789:=[{%\"*&") {
			break
		}
		words = append(words, w)
	}
	if len(words) == 0 {
		return "?" + short(msg, 20)
	}
	return strings.Join(words, " ")
}

// errText : erreur sans l'URL complète d'une requête HTTP (longue, et elle contient notre ID de pair).
func errText(e error) string {
	var ue *url.Error
	if errors.As(e, &ue) {
		return ue.Op + ": " + ue.Err.Error()
	}
	return e.Error()
}

// logged : messages d'anacrolix sous l'avertissement.
func (j *journal) logged(r slog.Record, attrs []slog.Attr) {
	j.mu.Lock()
	defer j.mu.Unlock()
	k := debugKey(r.Message)
	if j.debug[k]++; j.debug[k] == 1 {
		f := map[string]any{"key": k, "msg": short(r.Message, 300)}
		var b strings.Builder
		r.Attrs(func(a slog.Attr) bool {
			fmt.Fprintf(&b, "%s=%v ", a.Key, a.Value)
			return true
		})
		if b.Len() > 0 {
			f["attrs"] = short(b.String(), 300)
		}
		j.write("dbg", time.Now(), false, f)
	}
	j.note(r)
	if cause, ok := failCause(r.Message); ok {
		j.fails[cause]++
		return
	}
	if r.Message != "announced" {
		return
	}
	f := map[string]any{}
	get := func(a slog.Attr) bool {
		switch a.Key {
		case "url":
			f["url"] = a.Value.String()
		case "err":
			if e, ok := a.Value.Any().(error); ok && e != nil {
				f["err"] = short(errText(e), 200)
			}
		case "resp":
			if v, ok := a.Value.Any().(tracker.AnnounceResponse); ok {
				f["peers"], f["seeders"], f["leechers"], f["interval"] = len(v.Peers), v.Seeders, v.Leechers, v.Interval
			}
		}
		return true
	}
	for _, a := range attrs {
		get(a)
	}
	r.Attrs(get)
	j.write("announce", time.Now(), false, f)
}

// note retient le message comme dernier message notable de la connexion qu'il nomme (dans le texte ou
// dans l'attribut peer) ; mu tenu.
func (j *journal) note(r slog.Record) {
	ptr, text := "", r.Message
	if m := msgPrefix.FindStringSubmatch(r.Message); m[1] != "" {
		ptr, text = m[1], r.Message[len(m[0]):]
	} else {
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "peer" {
				if m := connPtr.FindStringSubmatch(fmt.Sprint(a.Value.Any())); m != nil {
					ptr = m[1]
				}
				return false
			}
			return true
		})
	}
	c := j.byPtr[ptr]
	if c == nil {
		return
	}
	for _, s := range noNote {
		if strings.HasPrefix(text, s) {
			return
		}
	}
	c.note = short(text, 200)
}

// slogBridge : journal d'anacrolix. Avertissements et erreurs vers le journal technique de l'appli et
// le journal détaillé ; débogage dans le journal détaillé seulement (échecs, annonces, compteurs).
type slogBridge struct {
	j     *journal
	attrs []slog.Attr
}

func (h slogBridge) Enabled(_ context.Context, l slog.Level) bool {
	return l >= slog.LevelWarn || h.j != nil
}

func (h slogBridge) WithAttrs(as []slog.Attr) slog.Handler {
	return slogBridge{j: h.j, attrs: append(slices.Clip(h.attrs), as...)}
}

func (h slogBridge) WithGroup(string) slog.Handler { return h }

func (h slogBridge) Handle(_ context.Context, r slog.Record) error {
	if r.Level < slog.LevelWarn {
		if h.j != nil {
			h.j.logged(r, h.attrs)
		}
		return nil
	}
	var b strings.Builder
	b.WriteString(r.Message)
	r.Attrs(func(a slog.Attr) bool {
		fmt.Fprintf(&b, " %s=%v", a.Key, a.Value)
		return true
	})
	core.Log.Warnf("torrent : %s", b.String())
	h.j.event("warn", map[string]any{"msg": short(b.String(), 500)})
	return nil
}

// --- relevé chaque seconde (boucle du moteur, hors verrou d'anacrolix) ---

// tick écrit le relevé et les fermetures dont la raison a eu le temps d'arriver (prev : relevé
// précédent des pairs connectés, pour les octets et le débit juste avant). À appeler avant
// peerBook.rows, qui remplace prev. fields nil : fermetures seulement.
func (j *journal) tick(now time.Time, fields map[string]any, prev map[*torrent.PeerConn]peerPrev) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.prev = prev
	closed := j.flushCloses(false)
	for id, r := range j.reasons { // erreurs sans fermeture correspondante
		if now.Sub(r.at) > 5*time.Second {
			delete(j.reasons, id)
		}
	}
	if fields == nil { // moteur réel sans torrent chargé : fermetures seulement
		return
	}

	fields["opened"], fields["closed"], fields["early"] = j.opened, closed, j.early
	if len(j.fails) > 0 {
		fields["fails"] = j.fails
	}
	if j.hpErr > 0 {
		fields["hpErr"] = j.hpErr
	}
	j.write("tick", now, true, fields)
	j.opened, j.early, j.fails, j.hpErr = 0, 0, map[string]int{}, 0
}

// flushCloses écrit les fermetures dont la raison a eu le temps d'arriver (toutes avec all) ; mu tenu.
func (j *journal) flushCloses(all bool) (closed int) {
	keep := j.closing[:0]
	for _, c := range j.closing {
		if !all && c.reason == "" && !c.waited { // laisser à l'erreur de lecture le temps d'arriver
			c.waited = true
			keep = append(keep, c)
			continue
		}
		closed++
		f := map[string]any{"ih": c.ih, "addr": c.addr, "src": c.src, "utp": c.utp, "id": idClient(c.id),
			"lived": float64(c.closedAt.Sub(c.at).Milliseconds()) / 1000, "reason": short(c.reason, 200), "by": c.by}
		if v, ok := c.pc.PeerClientName.Load().(string); ok {
			f["client"] = v
		}
		if c.note != "" {
			f["note"] = c.note
		}
		if c.hp != "" {
			f["hp"] = c.hp
		}
		delete(j.byPtr, c.ptr)
		if p, ok := j.prev[c.pc]; ok {
			f["got"], f["sent"], f["down"], f["up"], f["pct"] = p.got, p.sent, p.row.Down, p.row.Up, p.row.Pct
			f["rawGot"], f["wasted"], f["good"], f["bad"] = p.row.rawGot, p.row.wasted, p.row.good, p.row.bad
		}
		if st, ok := j.state[stateKey(c.ih, c.addr)]; ok {
			f["st"], f["stAge"] = st, j.secs(c.closedAt)-j.secs(j.stateAt)
		}
		j.write("close", c.closedAt, false, f)
	}
	clear(j.closing[len(keep):])
	j.closing = keep
	return closed
}

// peersDue : le prochain relevé écrira la liste des pairs (lire alors le rapport d'état d'anacrolix,
// qui prend le verrou du client : pas à chaque seconde).
func (j *journal) peersDue(now time.Time) bool {
	if j == nil {
		return false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.f != nil && j.err == nil && now.Sub(j.peersAt) >= peersEvery
}

// peerFields : un pair de la liste, avec les données réservées au journal et son état (snap peut
// être nil).
func peerFields(r PeerRow, snap *statusSnap) map[string]any {
	f := map[string]any{"addr": r.Addr, "client": r.Client, "src": r.Src, "utp": r.UTP, "down": r.Down, "up": r.Up,
		"got": r.Got, "sent": r.Sent, "pct": r.Pct, "rawGot": r.rawGot, "wasted": r.wasted, "good": r.good, "bad": r.bad,
		"lived": r.lived}
	if snap != nil {
		if st, ok := snap.conns[r.Addr]; ok {
			f["st"] = st
		}
	}
	return f
}

// jpeers : les pairs connectés d'un torrent et sa part du rapport d'état (snap, nil si non lu).
type jpeers struct {
	ih   string
	list []PeerRow
	snap *statusSnap
}

// peers : toutes les 10 s, la liste des pairs connectés et leur état (snap : rapport d'état
// d'anacrolix lu juste avant, nil si peersDue était faux) ; le rapport complet va dans le fichier
// d'état toutes les 30 s. Puis le journal est vidé sur le disque.
func (j *journal) peers(now time.Time, ih string, list []PeerRow, snap *statusSnap) {
	raw := ""
	if snap != nil {
		raw = snap.raw
	}
	j.peersAll(now, raw, []jpeers{{ih: ih, list: list, snap: snap}})
}

// peersAll : peers pour plusieurs torrents d'un même client (raw : rapport d'état complet, "" si
// non lu ; une ligne « peers » par torrent).
func (j *journal) peersAll(now time.Time, raw string, all []jpeers) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if now.Sub(j.peersAt) >= peersEvery {
		j.peersAt = now
		state := map[string]connState{}
		for _, p := range all {
			rows := make([]map[string]any, len(p.list))
			for i, r := range p.list {
				rows[i] = peerFields(r, p.snap)
			}
			f := map[string]any{"list": rows}
			if p.ih != "" {
				f["ih"] = p.ih
			}
			if snap := p.snap; snap != nil {
				f["states"] = stateSummary(p.list, snap)
				f["pieces"], f["completed"], f["pieceRuns"], f["availFreq"] = snap.pieces, snap.completed, snap.pieceRuns, snap.availFreq
				if snap.statusErrs > 0 {
					f["statusErrs"] = snap.statusErrs
				}
				for addr, st := range snap.conns {
					state[stateKey(p.ih, addr)] = st
				}
			}
			j.write("peers", now, false, f)
		}
		if raw != "" {
			j.state, j.stateAt = state, now
			if now.Sub(j.rawAt) >= statusEvery {
				j.rawAt = now
				j.writeStatus(now, raw)
			}
		}
	}
	j.flushLocked()
}

// flushLocked vide le tampon sur le disque ; mu tenu.
func (j *journal) flushLocked() {
	if j.f != nil && j.err == nil {
		if err := j.w.Flush(); err != nil {
			j.err = err
		}
	}
}

// writeStatus ajoute un rapport d'état complet au fichier d'état ; mu tenu. Ses erreurs n'arrêtent
// pas le journal.
func (j *journal) writeStatus(at time.Time, raw string) {
	if j.statusN >= statusMax {
		return
	}
	if j.statusF == nil {
		f, err := os.Create(j.statusPath())
		if err != nil {
			core.Log.Warnf("rapport d'état des torrents : %v", err)
			j.statusN = statusMax
			return
		}
		j.statusF = f
	}
	n, err := fmt.Fprintf(j.statusF, "===== t=%.1f s (%s) =====\n%s\n", j.secs(at), at.Format("15:04:05"), raw)
	j.statusN += int64(n)
	if err != nil {
		core.Log.Warnf("rapport d'état des torrents : %v", err)
		j.statusN = statusMax
	}
}

// finalStatus : rapport d'état complet à la fermeture du moteur, dans le fichier d'état.
func (j *journal) finalStatus(raw string) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.f != nil && j.err == nil {
		j.writeStatus(time.Now(), raw)
	}
}

// end : fermetures en attente, puis dernière ligne, avec les messages de débogage d'anacrolix les
// plus fréquents. Ce qui arrive ensuite (fermeture du client) n'est plus écrit.
func (j *journal) end(fields map[string]any) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.flushCloses(true)
	type kv struct {
		k string
		n int
	}
	var top []kv
	for k, n := range j.debug {
		top = append(top, kv{k, n})
	}
	slices.SortFunc(top, func(a, b kv) int { return cmp.Compare(b.n, a.n) })
	dbg := map[string]int{}
	for _, e := range top[:min(len(top), 40)] {
		dbg[e.k] = e.n
	}
	fields["debug"] = dbg
	if len(j.hp) > 0 {
		fields["holepunch"] = j.hp
	}
	j.write("end", time.Now(), true, fields)
	j.w.Flush()
	j.err = errors.New("journal terminé")
}
