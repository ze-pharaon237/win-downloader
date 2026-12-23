package torrent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	pp "github.com/anacrolix/torrent/peer_protocol"
	"github.com/anacrolix/torrent/tracker"

	"ngblays-downloader/internal/store"
)

func readJournal(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("ligne illisible %q : %v", sc.Text(), err)
		}
		out = append(out, m)
	}
	return out
}

func fakeConn(n int, id string) *torrent.PeerConn {
	pc := &torrent.PeerConn{}
	pc.RemoteAddr = &net.TCPAddr{IP: net.IPv4(10, 0, 0, byte(n)), Port: 6881}
	pc.Network = "udp4"
	pc.Discovery = torrent.PeerSourceTracker
	copy(pc.PeerID[:], id+strconv.Itoa(n))
	return pc
}

// Qui ferme : l'erreur de lecture arrive avant la fermeture quand c'est le pair, après quand
// c'est anacrolix ; sans erreur, la fermeture est écrite au relevé suivant sans raison.
func TestJournalCloseReasons(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j.jsonl")
	start := time.Now()
	j := openJournal(path, start)
	byPeer, byUs, silent, early := fakeConn(1, "-qB4630-"), fakeConn(2, "-TR4050-"), fakeConn(3, "xyz"), fakeConn(4, "-UT0001-")
	for _, pc := range []*torrent.PeerConn{byPeer, byUs, silent} {
		j.added(pc)
	}
	j.status(torrent.StatusUpdatedEvent{Event: torrent.PeerDisconnected, PeerId: byPeer.PeerID, Error: errors.New("EOF")})
	j.closed(byPeer)
	j.closed(byUs)
	j.closed(silent)
	j.closed(early) // jamais ajoutée
	prev := map[*torrent.PeerConn]peerPrev{byPeer: {got: 5 << 20, row: PeerRow{Down: 7 << 20}}}
	j.tick(time.Now(), map[string]any{"peers": 0}, prev)
	j.status(torrent.StatusUpdatedEvent{Event: torrent.PeerDisconnected, PeerId: byUs.PeerID, Error: errors.New("use of closed network connection")})
	j.tick(time.Now(), map[string]any{"peers": 0}, nil)
	j.end(map[string]any{"state": "stopped"})
	j.close()

	lines := readJournal(t, path)
	closes := map[string]map[string]any{}
	var ticks []map[string]any
	opens := 0
	for _, l := range lines {
		switch l["ev"] {
		case "open":
			opens++
		case "close":
			closes[l["addr"].(string)] = l
		case "tick":
			ticks = append(ticks, l)
		}
	}
	if opens != 3 || len(closes) != 3 || len(ticks) != 2 {
		t.Fatalf("%d open, %d close, %d tick : %v", opens, len(closes), len(ticks), lines)
	}
	if c := closes["10.0.0.1:6881"]; c["by"] != "peer" || c["reason"] != "EOF" || c["got"] != float64(5<<20) || c["id"] != "qB4630" {
		t.Errorf("fermée par le pair : %v", c)
	}
	if c := closes["10.0.0.2:6881"]; c["by"] != "us" || c["reason"] != "use of closed network connection" {
		t.Errorf("fermée par anacrolix : %v", c)
	}
	if c := closes["10.0.0.3:6881"]; c["by"] != "" || c["reason"] != "" || c["id"] != "" {
		t.Errorf("fermée sans raison : %v", c)
	}
	if ticks[0]["opened"] != 3.0 || ticks[0]["early"] != 1.0 || ticks[0]["closed"] != 1.0 || ticks[1]["closed"] != 2.0 {
		t.Errorf("compteurs des relevés : %v", ticks)
	}
	if lines[len(lines)-1]["ev"] != "end" {
		t.Errorf("dernière ligne : %v", lines[len(lines)-1])
	}
}

// Messages de débogage d'anacrolix : causes d'échec comptées au relevé, réponses des trackers écrites.
func TestJournalDebugLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j.jsonl")
	j := openJournal(path, time.Now())
	log := slog.New(slogBridge{j: j})
	log.Debug("error establishing outgoing connection to 1.2.3.4:5: all initial dials failed")
	log.Debug("error establishing outgoing connection to 1.2.3.4:6: all initial dials failed")
	log.Debug("error establishing outgoing connection to [::1]:7: header obfuscation handshake: EOF")
	log.Debug("error running handshook conn: adding connection: existing connection preferred")
	log.Debug("error running handshook conn: main read loop: EOF")
	log.With("url", "udp://tracker.example:1337").Debug("announced",
		"resp", tracker.AnnounceResponse{Interval: 1800, Seeders: 12, Leechers: 40, Peers: make([]tracker.Peer, 50)}, "err", nil)
	log.With("url", "http://dead.example/announce").Debug("announced", "resp", tracker.AnnounceResponse{},
		"err", &url.Error{Op: "Get", URL: "http://dead.example/announce?peer_id=-GT0003-secret", Err: errors.New("timeout")})
	j.tick(time.Now(), map[string]any{}, nil)
	pc := fakeConn(9, "-qB4630-") // fermée juste avant la fin : écrite par end
	j.added(pc)
	log.Debug(fmt.Sprintf("e75a1a6b922815d64cfa9b8904208d3a85143495: *torrent.PeerConn %p: updating requests", pc))
	log.Debug(fmt.Sprintf("*torrent.PeerConn %p: is mutually complete; dropping", pc))
	log.Debug(fmt.Sprintf("e75a1a6b922815d64cfa9b8904208d3a85143495: *torrent.PeerConn %p: updating requests", pc))
	j.closed(pc)
	j.end(map[string]any{})
	j.closed(fakeConn(8, "-qB4630-")) // après end : ignorée
	j.close()

	var tick, end map[string]any
	var ann []map[string]any
	closes, dbgs := 0, map[string]bool{}
	for _, l := range readJournal(t, path) {
		switch l["ev"] {
		case "tick":
			tick = l
		case "end":
			end = l
		case "announce":
			ann = append(ann, l)
		case "close":
			closes++
			if l["note"] != "is mutually complete; dropping" {
				t.Errorf("note : %v", l)
			}
		case "dbg":
			dbgs[l["key"].(string)] = true
		}
	}
	if closes != 1 {
		t.Errorf("%d fermetures écrites, 1 attendue", closes)
	}
	if !dbgs["announced"] || !dbgs["error establishing outgoing connection to"] || !dbgs["error running handshook"] ||
		!dbgs["updating requests"] || !dbgs["is mutually complete; dropping"] || len(dbgs) != 5 {
		t.Errorf("exemples de débogage : %v", dbgs)
	}
	fails, _ := tick["fails"].(map[string]any)
	if fails["dial"] != 2.0 || fails["hs-crypto"] != 1.0 || fails["dup"] != 1.0 || len(fails) != 3 {
		t.Errorf("causes : %v", fails)
	}
	if len(ann) != 2 || ann[0]["peers"] != 50.0 || ann[0]["seeders"] != 12.0 || ann[0]["url"] != "udp://tracker.example:1337" ||
		ann[1]["err"] != "Get: timeout" {
		t.Errorf("annonces : %v", ann)
	}
	if dbg, _ := end["debug"].(map[string]any); dbg["error establishing outgoing connection to"] != 3.0 {
		t.Errorf("compteurs de débogage : %v", end["debug"])
	}
}

// Sans journal (fichier impossible à créer), l'essai se fait quand même.
func TestJournalNil(t *testing.T) {
	j := openJournal(filepath.Join(t.TempDir(), "absent", "j.jsonl"), time.Now())
	if j != nil {
		t.Fatal("journal créé dans un dossier absent")
	}
	j.event("start", map[string]any{})
	j.tick(time.Now(), map[string]any{}, nil)
	j.peers(time.Now(), "", nil, nil)
	j.end(map[string]any{})
	j.close()
	slog.New(slogBridge{}).Debug("rien")
	if (slogBridge{}).Enabled(context.Background(), slog.LevelDebug) {
		t.Error("débogage demandé sans journal")
	}
}

// Essai réel, seulement à la demande : TORRENT_LIVE=<magnet> [TORRENT_LIVE_SECS=60] [TORRENT_LIVE_DIR=…].
// Moteur réel avec les réglages validés par les essais (connexions rapides, relance des pairs,
// 512 Mio de pièces en cours) et le journal détaillé, dans TORRENT_LIVE_DIR/journaux.
func TestLive(t *testing.T) {
	src := os.Getenv("TORRENT_LIVE")
	if src == "" {
		t.Skip("TORRENT_LIVE non réglé")
	}
	secs, _ := strconv.Atoi(os.Getenv("TORRENT_LIVE_SECS"))
	secs = max(secs, 20)
	dir := os.Getenv("TORRENT_LIVE_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	jdir := filepath.Join(dir, "journaux")
	db, err := store.Open(filepath.Join(dir, store.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	e, err := NewEngine(EngineConfig{DB: db, UPnP: true, UTP: true, DHT: true, PEX: true, Encryption: "prefer",
		Conns: 150, PipeMiB: 512, DialRate: 30, HalfOpen: 150, HalfOpenTotal: 300, DialTimeoutSec: 7,
		Retry: true, RetryDelay: time.Minute, RetryMaxFails: 3, LowReserve: 50, JournalDir: jdir})
	if err != nil {
		t.Fatal(err)
	}
	h, _, err := e.Add(Source{Magnet: src, Dir: dir})
	if err != nil {
		e.Close()
		t.Fatal(err)
	}
	h.SetMode(ModeDownload)
	time.Sleep(time.Duration(secs) * time.Second)
	s := h.Stats()
	e.Close()
	t.Logf("%d / %d octets, %d pairs (%d seeds), réserve %d", s.Done, s.Wanted, s.Peers, s.Seeds, s.Known)
	names, _ := filepath.Glob(filepath.Join(jdir, "torrents-*.jsonl"))
	if len(names) != 1 {
		t.Fatalf("journaux : %v", names)
	}
	lines := readJournal(t, names[0])
	evs := map[string]int{}
	for _, l := range lines {
		evs[l["ev"].(string)]++
	}
	if evs["start"] != 1 || evs["end"] != 1 || evs["tick"] == 0 {
		t.Errorf("événements %v", evs)
	}
	t.Logf("journal %s : %v", names[0], evs)
}

// Auteur d'une fermeture d'après sa raison : un message refusé par anacrolix arrive avant la
// fermeture comme une coupure du pair, mais c'est anacrolix qui coupe.
func TestClosedBy(t *testing.T) {
	for reason, want := range map[string]string{
		"": "",
		"decoding message: reading message length: EOF":                                                                        "peer",
		"decoding message: reading fields for message type Piece: uTP connection timed out":                                    "peer",
		"read tcp 1.2.3.4:5->6.7.8.9:10: wsarecv: An existing connection was forcibly closed by …":                             "peer",
		"read tcp 1.2.3.4:5->6.7.8.9:10: wsarecv: An established connection was aborted by the software in your host machine.": "us",
		"use of closed network connection":                                                                                     "us",
		"unmarshalling ut_holepunch message: buffer too small to be valid":                                                     "us",
		"receiving pex message: last received only 5ms ago":                                                                    "us",
	} {
		if got := closedBy(reason); got != want {
			t.Errorf("closedBy(%q) = %q, attendu %q", reason, got, want)
		}
	}
}

// Messages ut_holepunch : octets bruts écrits, verdict du décodeur d'anacrolix, octets du message
// refusé repris dans la fermeture, décompte dans la ligne de fin ; les « error » acceptés seulement
// comptés dans le relevé (hpErr) ; les autres extensions sont ignorées.
func TestJournalHolepunch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "j.jsonl")
	j := openJournal(path, time.Now())
	pc := fakeConn(1, "-qB5310-")
	pc.LocalLtepProtocolMap = &torrent.LocalLtepProtocolMap{Index: []pp.ExtensionName{
		pp.ExtensionNameMetadata, "ut_holepunch", pp.ExtensionNamePex}, NumBuiltin: 3}
	pc.PeerClientName.Store("qBittorrent/5.3.1")
	j.added(pc)
	bad := []byte{1, 0, 5, 6, 7}                             // connect tronqué : illisible même corrigé
	full := []byte{2, 0, 5, 6, 7, 8, 0x1a, 0xe1, 0, 0, 0, 1} // error complet
	conn := []byte{1, 0, 5, 6, 7, 8, 0x1a, 0xe1, 0, 0, 0, 0} // connect complet
	j.extMsg(torrent.PeerConnReadExtensionMessageEvent{PeerConn: pc, ExtensionNumber: 2, Payload: full})
	j.extMsg(torrent.PeerConnReadExtensionMessageEvent{PeerConn: pc, ExtensionNumber: 2, Payload: full})
	j.extMsg(torrent.PeerConnReadExtensionMessageEvent{PeerConn: pc, ExtensionNumber: 2, Payload: conn})
	j.extMsg(torrent.PeerConnReadExtensionMessageEvent{PeerConn: pc, ExtensionNumber: 1, Payload: []byte("d8:msg_typei0ee")})
	j.extMsg(torrent.PeerConnReadExtensionMessageEvent{PeerConn: pc, ExtensionNumber: 2, Payload: bad})
	j.status(torrent.StatusUpdatedEvent{Event: torrent.PeerDisconnected, PeerId: pc.PeerID,
		Error: errors.New("unmarshalling ut_holepunch message: not enough bytes")})
	j.closed(pc)
	j.tick(time.Now(), map[string]any{}, nil)
	j.tick(time.Now(), map[string]any{}, nil)
	j.end(map[string]any{})
	j.close()

	var hps, ticks []map[string]any
	var cl, end map[string]any
	for _, l := range readJournal(t, path) {
		switch l["ev"] {
		case "tick":
			ticks = append(ticks, l)
		case "hp":
			hps = append(hps, l)
		case "close":
			cl = l
		case "end":
			end = l
		}
	}
	if len(hps) != 2 {
		t.Fatalf("%d messages ut_holepunch écrits : %v", len(hps), hps)
	}
	if len(ticks) != 2 || ticks[0]["hpErr"] != 2.0 || ticks[1]["hpErr"] != nil {
		t.Errorf("relevés : %v", ticks)
	}
	if h := hps[0]; h["ok"] != true || h["msg"] != "connect" || h["size"] != 12.0 || h["client"] != "qBittorrent/5.3.1" {
		t.Errorf("message accepté : %v", h)
	}
	if h := hps[1]; h["ok"] != false || h["msg"] != "connect" || h["size"] != 5.0 || h["hex"] != "0100050607" ||
		h["addrType"] != 0.0 || h["err"] != "not enough bytes" || h["id"] != "qB5310" {
		t.Errorf("message refusé : %v", h)
	}
	if cl["by"] != "us" || cl["hp"] != "0100050607" {
		t.Errorf("fermeture : %v", cl)
	}
	want := map[string]any{"qBittorrent error 12o accepté": 2.0, "qBittorrent connect 12o accepté": 1.0, "qBittorrent connect 5o refusé": 1.0}
	if got, _ := end["holepunch"].(map[string]any); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("décompte de fin : %v", end["holepunch"])
	}
}
