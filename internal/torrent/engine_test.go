package torrent

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"math"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

func TestFileDone(t *testing.T) {
	// 4 pièces de 10 octets, total 35 : fichiers [0,12) [12,12) [12,30) [30,35)
	files := []fileSpan{{0, 12}, {12, 0}, {12, 18}, {30, 5}}
	cases := []struct {
		runs []pieceRun
		want []int64
	}{
		{nil, []int64{0, 0, 0, 0}},
		{[]pieceRun{{4, true}}, []int64{12, 0, 18, 5}},
		{[]pieceRun{{1, true}, {2, false}, {1, true}}, []int64{10, 0, 0, 5}},
		{[]pieceRun{{1, false}, {2, true}, {1, false}}, []int64{2, 0, 18, 0}},
		{[]pieceRun{{3, false}, {1, true}}, []int64{0, 0, 0, 5}},
	}
	for _, c := range cases {
		if got := fileDone(files, c.runs, 10, 35); !slices.Equal(got, c.want) {
			t.Errorf("fileDone(%v) = %v, attendu %v", c.runs, got, c.want)
		}
	}
}

func TestSplitStatus(t *testing.T) {
	raw := "Listen port: 1234\n# Torrents: 2 (1 incomplete)\n\nNom A\n50% of 10 bytes\n" +
		"Infohash: AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nEnabled trackers:\n" +
		"    URL  Extra\n" +
		"    \"udp://a.example:1337/announce\"  next ann: 29m50s, last ann: 200 peers\n" +
		"    \"http://b.example/announce\"      next ann: anytime, last ann: never\n" +
		"    \"udp://c.example:80\"             next ann: anytime, last ann: dial: no such host, really\n" +
		"DHT Announces: 3\n" +
		"2 peer conns:\n" +
		"- 1.2.3.4:5-6.7.8.9:6881\n" +
		"    reqq: 1+0/(250/250):0/0, flags: ic:Tr,U,E,v1:i\n" +
		"- 1.2.3.4:5-9.9.9.9:51413\n" +
		"    reqq: 0+0/(1/1):0/0, flags: :I,v1:c\n" +
		"Nom B\n<missing metainfo>\nInfohash: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\nEnabled trackers:\n    URL  Extra\n"
	st := splitStatus(raw)
	a := st["aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"]
	if a == nil || st["bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"] == nil {
		t.Fatalf("torrents lus : %v", st)
	}
	if s := a.trackers["udp://a.example:1337/announce"]; s.peers != 200 || s.next != 29*60+50 || s.err != "" || s.never {
		t.Errorf("tracker a : %+v", s)
	}
	if s := a.trackers["http://b.example/announce"]; !s.never || s.next != 0 {
		t.Errorf("tracker b : %+v", s)
	}
	if s := a.trackers["udp://c.example:80"]; s.err != "dial: no such host, really" {
		t.Errorf("tracker c : %+v", s)
	}
	if len(a.trackers) != 3 {
		t.Errorf("%d trackers lus", len(a.trackers))
	}
	if !encrypted(a.conns.conns["6.7.8.9:6881"].Flags) || encrypted(a.conns.conns["9.9.9.9:51413"].Flags) {
		t.Errorf("chiffrement : %+v", a.conns.conns)
	}
}

// testEngine : moteur réel en local, sans DHT, PEX, UPnP ni uTP, sur un port libre ; journal
// détaillé dans journal s'il est donné.
func testEngine(t *testing.T, journal ...string) *anEngine {
	t.Helper()
	c := EngineConfig{StateDir: t.TempDir(), Port: 0, Encryption: "prefer", Conns: 50, PipeMiB: 64,
		DialRate: 10, HalfOpen: 25, HalfOpenTotal: 50, DialTimeoutSec: 5}
	if len(journal) > 0 {
		c.JournalDir = journal[0]
	}
	e, err := NewEngine(c)
	if err != nil {
		t.Fatal(err)
	}
	return e.(*anEngine)
}

// testTorrent : deux fichiers aléatoires dans dir/payload ; renvoie le .torrent et leurs contenus.
func testTorrent(t *testing.T, dir string) ([]byte, [][]byte) {
	t.Helper()
	root := filepath.Join(dir, "payload")
	os.MkdirAll(filepath.Join(root, "sous"), 0o755)
	var data [][]byte
	for i, name := range []string{"a.bin", filepath.Join("sous", "b.bin")} {
		b := make([]byte, 700<<10+i*1000)
		rand.Read(b)
		if err := os.WriteFile(filepath.Join(root, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
		data = append(data, b)
	}
	info := metainfo.Info{PieceLength: 64 << 10}
	if err := info.BuildFromFilePath(root); err != nil {
		t.Fatal(err)
	}
	ib, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mb, err := bencode.Marshal(metainfo.MetaInfo{InfoBytes: ib})
	if err != nil {
		t.Fatal(err)
	}
	return mb, data
}

func waitFor(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(d); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("délai dépassé : %s", what)
		}
	}
}

func TestEngineEndToEnd(t *testing.T) {
	seedDir, leechDir := t.TempDir(), t.TempDir()
	meta, data := testTorrent(t, seedDir)

	// Seed : les fichiers sont déjà là, anacrolix les vérifie.
	a := testEngine(t)
	defer a.Close()
	ha, isNew, err := a.Add(Source{Meta: meta, Dir: seedDir})
	if err != nil || !isNew {
		t.Fatalf("ajout au seed : %v %v", isNew, err)
	}
	m := ha.Meta()
	if m == nil || len(m.Files) != 2 || m.Files[0].Path != "payload/a.bin" || m.Files[1].Path != "payload/sous/b.bin" {
		t.Fatalf("métadonnées : %+v", m)
	}
	if _, again, _ := a.Add(Source{Meta: meta, Dir: seedDir}); again {
		t.Error("deuxième ajout du même torrent accepté")
	}
	ha.SetFiles([]bool{true, true})
	ha.SetMode(ModeSeed)
	waitFor(t, "vérification du seed", 20*time.Second, func() bool {
		s := ha.Stats()
		return !s.Checking && s.Wanted > 0 && s.Done == s.Wanted
	})

	// Téléchargement par magnet, un seul fichier choisi ; journal détaillé de ce moteur.
	jdir := filepath.Join(t.TempDir(), "journaux")
	defer func(d time.Duration) { peersEvery = d }(peersEvery)
	peersEvery = 0 // liste des pairs à chaque relevé : le téléchargement dure moins de 10 s
	b := testEngine(t, jdir)
	hb, _, err := b.Add(Source{Magnet: "magnet:?xt=urn:btih:" + ha.InfoHash(), Dir: leechDir})
	if err != nil {
		t.Fatal(err)
	}
	if hb.Meta() != nil || hb.FileDone() != nil {
		t.Fatal("métadonnées avant la recherche")
	}
	hb.SetMode(ModeDownload)
	bh := hb.(*anHandle)
	// Une seule adresse : avec AddClientPeer (IPv4 et IPv6), B ouvre deux connexions vers A, et
	// DropDuplicatePeerIds peut faire garder à chaque côté une connexion différente (les deux meurent).
	bh.mu.Lock()
	bh.t.AddPeers([]torrent.PeerInfo{{Addr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: a.cl.LocalPort()}, Trusted: true}})
	bh.mu.Unlock()
	select {
	case <-hb.GotInfo():
	case <-time.After(20 * time.Second):
		var w strings.Builder
		b.cl.WriteStatus(&w)
		var wa strings.Builder
		a.cl.WriteStatus(&wa)
		t.Fatalf("métadonnées pas reçues : %+v\n--- B ---\n%s\n--- A ---\n%s", hb.Stats(), w.String(), wa.String())
	}
	hb.SetFiles([]bool{true, false})
	waitFor(t, "téléchargement", 30*time.Second, func() bool {
		s := hb.Stats()
		return s.Wanted == int64(len(data[0])) && s.Done == s.Wanted
	})
	if p := hb.Peers(); len(p) != 1 || p[0].Got <= 0 || p[0].Have != 1 {
		t.Errorf("pairs : %+v", p)
	}
	got, err := os.ReadFile(filepath.Join(leechDir, "payload", "a.bin"))
	if err != nil || !bytes.Equal(got, data[0]) {
		t.Fatalf("fichier téléchargé différent (%v)", err)
	}
	// Journal : la liste des pairs (écrite à chaque relevé ici) doit montrer le seed avant son arrêt.
	waitFor(t, "pair dans le journal", 5*time.Second, func() bool { return journalHasPeer(jdir) })

	// Pairs perdus : le seed s'arrête, la connexion de B se ferme du côté du pair. Côté seed, la
	// fermeture due à l'arrêt n'est pas gardée.
	ha.SetMode(ModeStopped)
	waitFor(t, "pair perdu", 10*time.Second, func() bool { return hb.Lost().Total > 0 })
	if l := hb.Lost(); l.Total != 1 || len(l.Peers) != 1 || l.Peers[0].Got <= 0 || l.Peers[0].Addr == "" || l.Peers[0].Lived <= 0 {
		t.Errorf("pairs perdus : %+v", l)
	}
	time.Sleep(lostWait + bookEvery)
	if l := ha.Lost(); l.Total != 0 {
		t.Errorf("connexion fermée par l'arrêt gardée : %+v", l)
	}
	if !bytes.Equal(hb.MetaBytes(), meta) {
		// reconstruit depuis les métadonnées reçues : même info, donc même empreinte
		mi, err := metainfo.Load(bytes.NewReader(hb.MetaBytes()))
		if err != nil || mi.HashInfoBytes().HexString() != ha.InfoHash() {
			t.Errorf(".torrent reconstruit : %v", err)
		}
	}

	// Arrêt : hors du client, progression et cumuls gardés.
	st := hb.Stats()
	hb.SetMode(ModeStopped)
	if bh.t != nil {
		t.Fatal("torrent arrêté encore dans le client")
	}
	if s := hb.Stats(); s.Done != st.Done || s.Rx < st.Rx || s.Peers != 0 {
		t.Errorf("après l'arrêt : %+v, avant : %+v", s, st)
	}
	saved := hb.MetaBytes()
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	checkEngineJournal(t, jdir, hb.InfoHash())

	// Réouverture : la progression vient de la base des pièces, sans charger le torrent.
	b2, err := NewEngine(EngineConfig{StateDir: b.cfg.StateDir, Encryption: "prefer", Conns: 50, DialRate: 10, HalfOpen: 25,
		HalfOpenTotal: 50, DialTimeoutSec: 5})
	if err != nil {
		t.Fatal(err)
	}
	defer b2.Close()
	hb2, _, err := b2.Add(Source{Meta: saved, Dir: leechDir})
	if err != nil {
		t.Fatal(err)
	}
	if d := hb2.FileDone(); len(d) != 2 || d[0] != int64(len(data[0])) {
		t.Errorf("progression relue : %v", d)
	}

	// Retrait avec les données : fichiers et pièces oubliés.
	if err := hb2.Drop(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(leechDir, "payload")); !os.IsNotExist(err) {
		t.Errorf("dossier du torrent encore là : %v", err)
	}
	hb3, isNew, _ := b2.Add(Source{Meta: saved, Dir: leechDir})
	if !isNew || hb3.FileDone()[0] != 0 {
		t.Errorf("pièces encore connues après le retrait : %v", hb3.FileDone())
	}
}

// Un NaN ou un infini envoyé à l'interface ferme l'appli (erreur fatale de Wails) : tout ce que le
// module envoie doit s'encoder en JSON, même avec des débits aberrants.
func TestNoNaN(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	it := &item{id: hashA, state: StateDownloading, down: nan, up: inf, st: HandleStats{Wanted: 10}}
	m := &Module{items: []*item{it}}
	if _, err := json.Marshal(m.listEvent()); err != nil {
		t.Fatalf("liste : %v", err)
	}
	it.down = inf
	if _, err := json.Marshal(m.listEvent()); err != nil {
		t.Fatalf("liste (ETA) : %v", err)
	}
	if _, _, _, s := m.Activity(); math.IsNaN(s) || math.IsInf(s, 0) {
		t.Fatalf("activité : %v", s)
	}
}

// checkEngineJournal : le journal détaillé du moteur B (TestEngineEndToEnd) : début, modes,
// métadonnées, relevés par torrent, connexion ouverte puis fermée par le pair, liste des pairs avec
// leur état, rapport d'état, fin.
func checkEngineJournal(t *testing.T, dir, ih string) {
	t.Helper()
	names, _ := filepath.Glob(filepath.Join(dir, "torrents-*.jsonl"))
	if len(names) != 1 {
		t.Fatalf("journaux : %v", names)
	}
	n := map[string]int{}
	var modes []string
	var tick, open, closed, peers, end map[string]any
	for _, l := range readJournal(t, names[0]) {
		ev := l["ev"].(string)
		n[ev]++
		switch ev {
		case "mode":
			modes = append(modes, l["mode"].(string))
		case "tick":
			if ts, ok := l["torrents"].([]any); ok && len(ts) == 1 && tick == nil {
				tick = ts[0].(map[string]any)
			}
		case "open":
			open = l
		case "close":
			closed = l
		case "peers":
			if list, _ := l["list"].([]any); len(list) == 1 && peers == nil {
				peers = l
			}
		case "end":
			end = l
		}
	}
	if n["start"] != 1 || n["meta"] != 1 || n["end"] != 1 || n["tick"] == 0 {
		t.Errorf("événements : %v", n)
	}
	if !slices.Equal(modes, []string{"download", "stopped"}) {
		t.Errorf("modes : %v", modes)
	}
	if tick == nil || tick["ih"] != ih || tick["mode"] != "download" {
		t.Errorf("relevé : %v", tick)
	}
	if open == nil || open["ih"] != ih || closed == nil || closed["ih"] != ih || closed["by"] != "peer" {
		t.Errorf("connexion : %v / %v", open, closed)
	}
	if peers == nil || peers["ih"] != ih {
		t.Errorf("pairs : %v", peers)
	} else if p := peers["list"].([]any)[0].(map[string]any); p["st"] == nil {
		t.Errorf("pair sans état : %v", p)
	}
	if end == nil || end["state"] != "closed" {
		t.Errorf("fin : %v", end)
	}
	if fi, err := os.Stat(strings.TrimSuffix(names[0], ".jsonl") + "-etat.txt"); err != nil || fi.Size() == 0 {
		t.Errorf("rapport d'état : %v", err)
	}
}

// journalHasPeer : une ligne « peers » du journal (déjà sur le disque) montre un pair connecté.
func journalHasPeer(dir string) bool {
	names, _ := filepath.Glob(filepath.Join(dir, "torrents-*.jsonl"))
	if len(names) != 1 {
		return false
	}
	b, _ := os.ReadFile(names[0])
	for line := range strings.Lines(string(b)) {
		var m struct {
			Ev   string `json:"ev"`
			List []any  `json:"list"`
		}
		if json.Unmarshal([]byte(line), &m) == nil && m.Ev == "peers" && len(m.List) == 1 {
			return true
		}
	}
	return false
}

func TestPruneJournals(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"20261201-100000", "20261202-100000", "20261203-100000"} {
		os.WriteFile(filepath.Join(dir, "torrents-"+d+".jsonl"), nil, 0o644)
		os.WriteFile(filepath.Join(dir, "torrents-"+d+"-etat.txt"), nil, 0o644)
	}
	os.WriteFile(filepath.Join(dir, "autre.txt"), nil, 0o644)
	pruneJournals(dir, 1)
	names, _ := filepath.Glob(filepath.Join(dir, "*"))
	for i := range names {
		names[i] = filepath.Base(names[i])
	}
	if want := []string{"autre.txt", "torrents-20261203-100000-etat.txt", "torrents-20261203-100000.jsonl"}; !slices.Equal(names, want) {
		t.Errorf("restants : %v", names)
	}
}
