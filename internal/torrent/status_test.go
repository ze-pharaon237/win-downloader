package torrent

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"golang.org/x/time/rate"
)

// Rapport d'état au format d'anacrolix v1.66.2 (Client.WriteStatus) : deux connexions, dont une
// fermée, et la ligne « requested pieces » collée à la suivante comme le fait anacrolix.
const sampleStatus = `Listen port: 42069
Num Pieces: 2950 (649 completed)
Piece States: 649 complete, 12 partial, 2289 queued
Piece availability frequency: 1: 3, 98: 2947
2 peer conns:
- 192.168.8.125:42069-77.225.115.145:56100
  peer id: "-qB5310-uYojrI_-geH."
  extensions: 0000000000100005
  ltep extensions: map[ut_holepunch:4 ut_metadata:2 ut_pex:1]
  pex: 40 conns, 0 unsent events
  reqq: 250+3/(250/500):0/250, flags: i:Tr,v1:
  bep40-prio: 1a2b3c4d
  last msg: 0.02s ago, connected: 46.40s ago, last helpful: 0.02s ago, itime: 46.3s, etime: 45.9s
  2950/2950 completed, chunks uploaded: 0
  requested pieces: 700(64) 701(64) 702(122)12 pieces touched, good chunks: 5880/5881, dr: 9830.5 KiB/s

- CLOSED: 0.0.0.0:42069-5.76.253.75:1026
  peer id: "-qB5100-xxxxxxxxxxxx"
  extensions: 0000000000100005
  ltep extensions: map[]
  pex: unsupported
  reqq: 0+0/(64/250):2/250, flags: ic:I,U,E,v1:ic
  bep40-prio: 00000000
  last msg: 3.10s ago, connected: 200.00s ago, last helpful: never, itime: 200s, etime: 0s
  2950/2950 completed, chunks uploaded: 0
  requested pieces:0 pieces touched, good chunks: 0/0, dr: 0.0 KiB/s

regular tracker announcer:
`

func TestParseStatus(t *testing.T) {
	s := parseStatus(sampleStatus)
	if s.statusErrs != 0 || len(s.conns) != 2 {
		t.Fatalf("%d erreurs, %d connexions : %+v", s.statusErrs, len(s.conns), s.conns)
	}
	if s.pieces != 2950 || s.completed != 649 || s.pieceRuns != "649 complete, 12 partial, 2289 queued" || s.availFreq != "1: 3, 98: 2947" {
		t.Errorf("pièces : %+v", s)
	}
	a := s.conns["77.225.115.145:56100"]
	if !a.AmInterested || a.AmChoking || a.PeerInterested || a.PeerChoking || a.Reqs != 250 || a.Cancelled != 3 ||
		a.MaxReqs != 250 || a.PeerMaxReqs != 500 || a.PeerReqs != 0 || a.LastHelpful != 0.02 || a.Connected != 46.4 ||
		a.ITime != "46.3s" || a.Has != 2950 || a.ReqPieces != 3 || a.Touched != 12 || a.GoodChunks != 5880 ||
		a.Chunks != 5881 || a.DRKiB != 9830.5 {
		t.Errorf("connexion active : %+v", a)
	}
	b := s.conns["5.76.253.75:1026"]
	if !b.AmInterested || !b.AmChoking || !b.PeerInterested || !b.PeerChoking || b.Reqs != 0 || b.PeerReqs != 2 ||
		b.LastHelpful != -1 || b.ReqPieces != 0 || b.Touched != 0 || b.Flags != "ic:I,U,E,v1:ic" {
		t.Errorf("connexion refusée : %+v", b)
	}
	list := []PeerRow{{Addr: "77.225.115.145:56100", Down: 9 << 20, Pct: 100}, {Addr: "5.76.253.75:1026", Pct: 100}, {Addr: "1.2.3.4:5"}}
	n := stateSummary(list, s)
	if n["unchokedActive"] != 1 || n["chokedIdle"] != 1 || n["unknown"] != 1 || n["seeds"] != 2 || n["seedsUnchoked"] != 1 || n["reqs"] != 250 {
		t.Errorf("bilan : %v", n)
	}
}

// Vrai rapport d'anacrolix, entre deux clients sur la machine : le format lu doit être celui de la
// version compilée (sinon statusErrs, ou la connexion n'est pas retrouvée par son adresse).
func TestParseRealStatus(t *testing.T) {
	src := t.TempDir()
	data := make([]byte, 1<<20)
	rand.Read(data)
	if err := os.WriteFile(filepath.Join(src, "data.bin"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	info := metainfo.Info{PieceLength: 64 << 10}
	if err := info.BuildFromFilePath(filepath.Join(src, "data.bin")); err != nil {
		t.Fatal(err)
	}
	var mi metainfo.MetaInfo
	var err error
	if mi.InfoBytes, err = bencode.Marshal(info); err != nil {
		t.Fatal(err)
	}
	// Le seed n'envoie que 1 Kio/s : le téléchargement reste en cours pendant tout le test.
	newClient := func(dir string, up *rate.Limiter) *torrent.Client {
		cfg := torrent.TestingConfig(t)
		cfg.DataDir, cfg.Seed, cfg.KeepAliveTimeout, cfg.DisableUTP = dir, true, time.Minute, true
		cfg.MaxAllocPeerRequestDataPerConn = torrent.NewDefaultClientConfig().MaxAllocPeerRequestDataPerConn
		if up != nil {
			cfg.UploadRateLimiter = up
		}
		cl, err := torrent.NewClient(cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cl.Close() })
		return cl
	}
	seeder, leecher := newClient(src, rate.NewLimiter(1<<10, 16<<10)), newClient(t.TempDir(), nil)
	st, err := seeder.AddTorrent(&mi)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.VerifyData(); err != nil {
		t.Fatal(err)
	}
	lt, err := leecher.AddTorrent(&mi)
	if err != nil {
		t.Fatal(err)
	}
	lt.DownloadAll()
	lt.AddClientPeer(seeder)

	// Le client peut se connecter au seed par plusieurs adresses (IPv4, IPv6) : toutes doivent être
	// retrouvées dans le rapport, et l'une d'elles doit télécharger.
	var snap *statusSnap
	var addrs []string
	addr := ""
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && addr == ""; time.Sleep(50 * time.Millisecond) {
		addrs = addrs[:0]
		for _, pc := range lt.PeerConns() {
			if pc.RemoteAddr != nil {
				addrs = append(addrs, pc.RemoteAddr.String())
			}
		}
		if len(addrs) == 0 {
			continue
		}
		snap = parseStatus(clientStatus(leecher))
		for _, a := range addrs {
			if c, ok := snap.conns[a]; ok && c.Has == info.NumPieces() && c.AmInterested && c.Reqs > 0 {
				addr = a
			}
		}
	}
	if snap == nil {
		t.Fatal("pas de connexion entre les deux clients")
	}
	if snap.statusErrs != 0 {
		t.Fatalf("%d lignes illisibles dans :\n%s", snap.statusErrs, snap.raw)
	}
	for _, a := range addrs {
		if _, ok := snap.conns[a]; !ok {
			t.Errorf("connexion %s introuvable dans :\n%s", a, snap.raw)
		}
	}
	c, ok := snap.conns[addr]
	if !ok {
		t.Fatalf("aucune connexion qui télécharge parmi %v dans :\n%s", addrs, snap.raw)
	}
	if c.Has != info.NumPieces() || !c.AmInterested || c.PeerChoking || c.Reqs == 0 || c.Connected < 0 || !strings.Contains(c.Flags, ":") || c.MaxReqs == 0 {
		t.Errorf("état lu %+v dans :\n%s", c, snap.raw)
	}
	if snap.pieces != info.NumPieces() || snap.pieceRuns == "" {
		t.Errorf("pièces %d (%q) dans :\n%s", snap.pieces, snap.pieceRuns, snap.raw)
	}

	// Journal : état dans la liste des pairs, rapport complet dans le fichier d'état.
	path := filepath.Join(t.TempDir(), "j.jsonl")
	j := openJournal(path, time.Now())
	j.peers(time.Now(), "", []PeerRow{{Addr: addr, Pct: 100}}, snap)
	j.close()
	var peers map[string]any
	for _, l := range readJournal(t, path) {
		if l["ev"] == "peers" {
			peers = l
		}
	}
	list, _ := peers["list"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["st"] == nil || peers["states"] == nil {
		t.Errorf("relevé des pairs : %v", peers)
	}
	if b, err := os.ReadFile(strings.TrimSuffix(path, ".jsonl") + "-etat.txt"); err != nil || !strings.Contains(string(b), addr) {
		t.Errorf("fichier d'état : %v", err)
	}
}

func TestExpvarAndConfig(t *testing.T) {
	before := expvarInts()
	if len(before) == 0 {
		t.Fatal("aucun compteur expvar")
	}
	if d := expvarDiff(map[string]int64{"a": 1, "b": 2}, map[string]int64{"a": 1, "b": 5, "c": 1}); len(d) != 2 || d["b"] != 3 || d["c"] != 1 {
		t.Errorf("différence : %v", d)
	}
	e := testEngine(t)
	defer e.Close()
	f := configFields(e.clientConfig())
	if f["EstablishedConnsPerTorrent"] != 50 || f["Seed"] != true || f["NominalDialTimeout"] != "5s" || f["DialRateLimiter"] == nil {
		t.Errorf("réglages : %v", f)
	}
}
