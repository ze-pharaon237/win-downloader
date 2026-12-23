package torrent

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ngblays-downloader/internal/core"
)

const (
	hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	hashC = "cccccccccccccccccccccccccccccccccccccccc"
)

type testEnv struct {
	t   *testing.T
	m   *Module
	e   *fakeEngine
	cfg *Config
	now time.Time
}

func newEnv(t *testing.T, stateDir string, e *fakeEngine) *testEnv {
	t.Helper()
	cfg := &Config{Dir: filepath.Join(t.TempDir(), "Torrents"), MaxActive: 2, SeedUntil: "ratio", SeedRatio: 1}
	var f EngineFactory
	if e != nil {
		f = func() (Engine, error) { return e, nil }
	}
	m := New(testDB(t, stateDir), f, func() Config { c := *cfg; return c })
	m.load()
	return &testEnv{t: t, m: m, e: e, cfg: cfg, now: time.Now()}
}

func (v *testEnv) tick() {
	v.now = v.now.Add(tickEvery)
	v.m.tick(v.now)
}

func (v *testEnv) add(in AddIn) string {
	v.t.Helper()
	id, err := v.m.add(in)
	if err != nil {
		v.t.Fatalf("add : %v", err)
	}
	return id
}

func (v *testEnv) row(id string) Row {
	v.t.Helper()
	for _, r := range v.m.rows() {
		if r.ID == id {
			return r
		}
	}
	v.t.Fatalf("torrent %s absent de la liste", id)
	return Row{}
}

func (v *testEnv) states() []State {
	var out []State
	for _, r := range v.m.rows() {
		out = append(out, r.State)
	}
	return out
}

func TestAddSources(t *testing.T) {
	v := newEnv(t, t.TempDir(), newFakeEngine())
	for _, src := range []string{"", "   ", "pas un torrent", filepath.Join(t.TempDir(), "absent.torrent"), t.TempDir()} {
		if _, err := v.m.add(AddIn{Source: src}); err == nil {
			t.Errorf("source %q acceptée", src)
		}
	}
	// empreinte seule, magnet, chemin d'un .torrent, contenu d'un .torrent
	if id := v.add(AddIn{Source: strings.ToUpper(hashA)}); id != hashA {
		t.Fatalf("empreinte : %s", id)
	}
	if _, err := v.m.add(AddIn{Source: "magnet:?xt=urn:btih:" + hashA}); !errors.Is(err, errExists) {
		t.Fatalf("doublon : %v", err)
	}
	p := filepath.Join(t.TempDir(), "b.torrent")
	os.WriteFile(p, fakeTorrent(hashB, "B", false, 100), 0o644)
	if id := v.add(AddIn{Source: `"` + p + `"`}); id != hashB {
		t.Fatalf("fichier : %s", id)
	}
	v.add(AddIn{Torrent: fakeTorrent(hashC, "C", false, 100)})
	if len(v.m.rows()) != 3 {
		t.Fatalf("liste : %+v", v.m.rows())
	}
	if _, err := os.Stat(v.cfg.Dir); err != nil {
		t.Fatal("le dossier des torrents doit être créé à l'ajout")
	}

	// sans moteur : refusé, avec une erreur reconnaissable (503 dans l'API)
	nv := newEnv(t, t.TempDir(), nil)
	if _, err := nv.m.add(AddIn{Source: hashA}); !errors.Is(err, errNoEngine) {
		t.Fatalf("sans moteur : %v", err)
	}
}

// File d'attente : MaxActive torrents téléchargent, les autres attendent ; un torrent fini libère sa
// place et passe en seed jusqu'au ratio.
// recEmitter garde les notifications publiées.
type recEmitter struct{ notes []core.Note }

func (r *recEmitter) Emit(ev string, data any) {
	if n, ok := data.(core.Note); ok && ev == core.EventNotify {
		r.notes = append(r.notes, n)
	}
}

func TestQueueAndSeed(t *testing.T) {
	v := newEnv(t, t.TempDir(), newFakeEngine())
	rec := &recEmitter{}
	v.m.emit = rec
	for _, h := range []string{hashA, hashB, hashC} {
		v.add(AddIn{Torrent: fakeTorrent(h, "T"+h[:1], false, 1000)})
	}
	v.tick()
	if got := v.states(); !slices.Equal(got, []State{StateDownloading, StateDownloading, StateQueued}) {
		t.Fatalf("états : %v", got)
	}
	if v.row(hashC).Queue != 1 || v.e.get(hashC).curMode() != ModeStopped || v.e.get(hashA).curMode() != ModeDownload {
		t.Fatal("file : le 3e attend, arrêté dans le moteur")
	}
	if !v.m.Busy() {
		t.Fatal("Busy pendant un téléchargement")
	}

	a := v.e.get(hashA)
	a.finish()
	v.tick()
	if got := v.states(); !slices.Equal(got, []State{StateSeeding, StateDownloading, StateDownloading}) {
		t.Fatalf("après la fin de A : %v", got)
	}
	if a.curMode() != ModeSeed || v.row(hashA).Completed == "" {
		t.Fatal("A doit envoyer, avec sa date de fin")
	}
	v.tick()
	if len(rec.notes) != 1 || rec.notes[0].Kind != "done" || rec.notes[0].ID != hashA || rec.notes[0].Tab != "torrents" {
		t.Fatalf("notification de fin : %+v", rec.notes)
	}

	// ratio atteint : fini pour de bon ; reprendre avec un ratio plus haut relance le seed
	a.set(func(s *HandleStats) { s.Tx = 1000 })
	v.tick()
	if v.row(hashA).State != StateDone || a.curMode() != ModeStopped {
		t.Fatalf("ratio 1 atteint : %s", v.row(hashA).State)
	}
	v.cfg.SeedRatio = 2
	v.tick()
	if v.row(hashA).State != StateDone {
		t.Fatal("monter le ratio ne relance pas un torrent fini")
	}
	if err := v.m.resume(hashA); err != nil {
		t.Fatal(err)
	}
	v.tick()
	if v.row(hashA).State != StateSeeding {
		t.Fatalf("reprise d'un torrent fini : %s", v.row(hashA).State)
	}

	// MaxActive à chaud
	v.cfg.MaxActive = 1
	v.tick()
	if got := v.states(); !slices.Equal(got, []State{StateSeeding, StateDownloading, StateQueued}) {
		t.Fatalf("MaxActive 1 : %v", got)
	}

	// pause : libère la place
	if err := v.m.pause(hashB); err != nil {
		t.Fatal(err)
	}
	v.tick()
	if got := v.states(); !slices.Equal(got, []State{StateSeeding, StatePaused, StateDownloading}) {
		t.Fatalf("pause : %v", got)
	}
	if n := v.m.pauseAll(); n != 2 {
		t.Fatalf("pauseAll : %d", n)
	}
	v.tick()
	if v.m.Busy() {
		t.Fatal("tout en pause : pas Busy")
	}
	if n := v.m.resumeAll(); n != 3 {
		t.Fatalf("resumeAll : %d", n)
	}

	// pas de seed
	v.cfg.SeedUntil = "done"
	v.tick()
	if v.row(hashA).State != StateDone {
		t.Fatal("seedUntil=done : fini sans seed")
	}
}

// Magnet : recherche des métadonnées hors file, puis choix des fichiers si les réglages le demandent.
func TestMagnetAndFileChoice(t *testing.T) {
	v := newEnv(t, t.TempDir(), newFakeEngine())
	v.cfg.AskFiles, v.cfg.MaxActive = true, 1
	v.add(AddIn{Torrent: fakeTorrent(hashB, "B", false, 10)})
	v.m.setFiles(hashB, []bool{true})
	id := v.add(AddIn{Source: "magnet:?xt=urn:btih:" + hashA + "&dn=x"})
	v.tick()
	if r := v.row(id); r.State != StateMetadata || r.Name != hashA || v.e.get(hashA).curMode() != ModeDownload {
		t.Fatalf("magnet : %+v", r)
	}
	if f, err := v.m.files(id); err != nil || len(f) != 0 {
		t.Fatalf("fichiers avant les métadonnées : %v, %v", f, err)
	}
	if err := v.m.setFiles(id, []bool{true}); !errors.Is(err, errConflict) {
		t.Fatalf("choix avant les métadonnées : %v", err)
	}

	v.e.giveInfo(hashA, fakeMeta{Hash: hashA, Name: "Film", Files: []MetaFile{{"Film/a.mkv", 900}, {"Film/a.nfo", 100}}})
	v.tick()
	if r := v.row(id); r.State != StateFiles || r.Name != "Film" || r.Files != 2 || v.e.get(hashA).curMode() != ModeStopped {
		t.Fatalf("attente du choix : %+v", r)
	}
	for _, bad := range [][]bool{{true}, {false, false}} {
		if err := v.m.setFiles(id, bad); err == nil {
			t.Errorf("choix %v accepté", bad)
		}
	}
	if err := v.m.setFiles(id, []bool{true, false}); err != nil {
		t.Fatal(err)
	}
	v.tick()
	r := v.row(id)
	if r.State != StateQueued || r.Size != 900 || r.Total != 1000 {
		t.Fatalf("après le choix (B occupe la seule place) : %+v", r)
	}
	f, _ := v.m.files(id)
	if len(f) != 2 || !f[0].Wanted || f[1].Wanted || f[0].Path != "Film/a.mkv" {
		t.Fatalf("fichiers : %+v", f)
	}
}

// Trackers des réglages et des listes : ajoutés aux torrents publics seulement, sans doublon.
func TestTrackersPublicOnly(t *testing.T) {
	v := newEnv(t, t.TempDir(), newFakeEngine())
	v.cfg.Trackers = []string{"udp://a.example:1/announce"}
	v.add(AddIn{Torrent: fakeTorrent(hashA, "pub", false, 10)})
	v.add(AddIn{Torrent: fakeTorrent(hashB, "priv", true, 10)})
	v.tick()
	if got := v.e.get(hashA).curTrackers(); !slices.Equal(got, v.cfg.Trackers) {
		t.Fatalf("public : %q", got)
	}
	if got := v.e.get(hashB).curTrackers(); len(got) != 0 {
		t.Fatalf("privé : %q", got)
	}
	v.cfg.Trackers = []string{"udp://a.example:1/announce", "udp://b.example:2/announce"}
	v.tick()
	if got := v.e.get(hashA).curTrackers(); len(got) != 2 {
		t.Fatalf("nouveau tracker des réglages : %q", got)
	}
	if got := v.e.get(hashB).curTrackers(); len(got) != 0 {
		t.Fatalf("privé, après changement : %q", got)
	}
}

// Reprise : la liste, les choix et les compteurs reviennent ; un magnet repris part de sa copie du .torrent.
func TestPersistence(t *testing.T) {
	dir := t.TempDir()
	v := newEnv(t, dir, newFakeEngine())
	v.cfg.AskFiles = true
	id := v.add(AddIn{Source: hashA})
	v.e.giveInfo(hashA, fakeMeta{Hash: hashA, Name: "Film", Files: []MetaFile{{"Film/a", 600}, {"Film/b", 400}}})
	v.tick()
	v.m.setFiles(id, []bool{false, true})
	v.add(AddIn{Torrent: fakeTorrent(hashB, "B", false, 10), Paused: true})
	v.tick()
	v.e.get(hashA).set(func(s *HandleStats) { s.Rx, s.Tx = 300, 50 })
	v.tick()
	v.m.Stop(t.Context())
	if !v.e.closed {
		t.Fatal("Stop doit fermer le moteur")
	}
	if b, _ := readMeta(testDB(t, dir), hashA); len(b) == 0 {
		t.Fatal("copie du .torrent du magnet attendue")
	}

	e2 := newFakeEngine()
	v2 := newEnv(t, dir, e2)
	if len(e2.adds) != 2 || len(e2.adds[0].Meta) == 0 {
		t.Fatalf("rechargement : %+v", e2.adds)
	}
	v2.tick()
	r := v2.row(hashA)
	if r.Name != "Film" || r.State != StateDownloading || r.Size != 400 || r.Uploaded != 50 {
		t.Fatalf("A repris : %+v", r)
	}
	if v2.row(hashB).State != StatePaused {
		t.Fatal("B doit rester en pause")
	}
	// les compteurs de la session précédente s'ajoutent à ceux de la nouvelle
	e2.get(hashA).set(func(s *HandleStats) { s.Tx = 10 })
	v2.tick()
	if r := v2.row(hashA); r.Uploaded != 60 {
		t.Fatalf("envoyé cumulé : %d", r.Uploaded)
	}

	// retirer avec les fichiers : le moteur efface, la copie du .torrent disparaît
	h := e2.get(hashA)
	if err := v2.m.remove(hashA, true); err != nil {
		t.Fatal(err)
	}
	if !h.dropped || !h.deleted {
		t.Fatal("Drop(true) attendu")
	}
	if b, _ := readMeta(testDB(t, dir), hashA); b != nil {
		t.Fatal("copie du .torrent à supprimer")
	}
	if err := v2.m.remove(hashA, false); !errors.Is(err, errNotFound) {
		t.Fatalf("retrait d'un inconnu : %v", err)
	}
}

// Chargement impossible au démarrage (moteur absent) : le torrent reste dans la liste, en erreur, et
// la liste n'est pas perdue.
func TestRestoreWithoutEngine(t *testing.T) {
	dir := t.TempDir()
	v := newEnv(t, dir, newFakeEngine())
	v.add(AddIn{Torrent: fakeTorrent(hashA, "A", false, 10)})
	v.tick()
	v.m.Stop(t.Context())

	v2 := newEnv(t, dir, nil)
	v2.tick()
	if r := v2.row(hashA); r.State != StateError || r.Error == "" || r.Name != "A" {
		t.Fatalf("sans moteur : %+v", r)
	}
	v2.m.Stop(t.Context())
	db := testDB(t, dir)
	if recs, _ := readRecords(db); len(recs) != 1 {
		t.Fatal("la liste doit être gardée")
	}

	// ligne illisible : rien n'est écrasé
	const bad = `{"name":"A","added":"pas une date"}`
	if _, err := db.Exec("UPDATE torrents SET record = ?", bad); err != nil {
		t.Fatal(err)
	}
	v3 := newEnv(t, dir, newFakeEngine())
	v3.add(AddIn{Source: hashB})
	v3.tick()
	v3.m.save()
	if ev := v3.m.listEvent(); ev.Error == "" {
		t.Fatal("erreur de lecture à signaler")
	}
	var rec string
	if db.QueryRow("SELECT record FROM torrents").Scan(&rec); rec != bad {
		t.Fatal("liste illisible écrasée")
	}
}

func TestRateWindow(t *testing.T) {
	var w rateWindow
	t0 := time.Now()
	w.add(t0, 0, 0)
	for i := 1; i <= 10; i++ {
		down, up := w.add(t0.Add(time.Duration(i)*500*time.Millisecond), int64(i)*500, int64(i)*50)
		if i >= 6 && (down < 999 || down > 1001 || up < 99 || up > 101) {
			t.Fatalf("t=%d : %v %v", i, down, up)
		}
	}
	if len(w.at) > 8 {
		t.Fatalf("fenêtre trop longue : %d échantillons", len(w.at))
	}
	if down, _ := w.add(t0.Add(6*time.Second), 0, 0); down != 0 { // compteurs repartis de zéro
		t.Fatalf("après remise à zéro : %v", down)
	}
}

func TestListEventActivity(t *testing.T) {
	v := newEnv(t, t.TempDir(), newFakeEngine())
	v.add(AddIn{Torrent: fakeTorrent(hashA, "A", false, 1000)})
	v.add(AddIn{Torrent: fakeTorrent(hashB, "B", false, 1000)})
	v.e.get(hashB).finish()
	var events []ListEvent
	v.m.emit = emitFunc(func(name string, data any) {
		if name == EventList {
			events = append(events, data.(ListEvent))
		}
	})
	v.tick()
	ev := v.m.listEvent()
	if ev.Downloading != 1 || ev.Seeding != 1 || len(events) != 1 {
		t.Fatalf("activité : %+v, %d événements", ev, len(events))
	}
	n, done, size, _ := v.m.Activity()
	if n != 1 || done != 0 || size != 1000 {
		t.Fatalf("Activity : %d %d %d", n, done, size)
	}
}

type emitFunc func(string, any)

func (f emitFunc) Emit(name string, data any) { f(name, data) }

func TestPeersAndTrackers(t *testing.T) {
	v := newEnv(t, "", newFakeEngine())
	v.cfg.Trackers = []string{"udp://t.example.org:1337/announce"}
	id := v.add(AddIn{Torrent: fakeTorrent(hashA, "A", false, 10)})
	v.e.get(hashA).mu.Lock()
	v.e.get(hashA).peerRows = []PeerInfo{{Addr: "1.2.3.4:5", Client: "qBittorrent/5.0.2", Src: "tracker", Have: 1}}
	v.e.get(hashA).mu.Unlock()
	v.tick()
	if p, err := v.m.peers(id); err != nil || len(p) != 1 || p[0].Client != "qBittorrent/5.0.2" {
		t.Fatalf("pairs : %v %+v", err, p)
	}
	if tr, err := v.m.trackers(id); err != nil || len(tr) != 1 || tr[0].URL != v.cfg.Trackers[0] {
		t.Fatalf("trackers : %v %+v", err, tr)
	}
	if _, err := v.m.peers(hashB); !errors.Is(err, errNotFound) {
		t.Fatalf("torrent inconnu : %v", err)
	}
	if r := v.row(id); r.PieceLen != 1<<20 {
		t.Fatalf("taille des pièces absente de la liste : %+v", r)
	}

	// torrent pas chargé (moteur absent) : listes vides, jamais nil (null en JSON)
	dir := t.TempDir()
	v2 := newEnv(t, dir, newFakeEngine())
	v2.add(AddIn{Source: hashC})
	v2.m.save()
	v3 := newEnv(t, dir, nil)
	if p, err := v3.m.peers(hashC); err != nil || p == nil || len(p) != 0 {
		t.Fatalf("sans moteur, pairs : %v %v", err, p)
	}
	if tr, err := v3.m.trackers(hashC); err != nil || tr == nil {
		t.Fatalf("sans moteur, trackers : %v %v", err, tr)
	}
}

// factoryEnv : module dont la fabrique rend successivement les moteurs (ou erreurs) donnés.
func factoryEnv(t *testing.T, stateDir string, out ...any) (*Module, *int) {
	t.Helper()
	calls := 0
	cfg := Config{Dir: filepath.Join(t.TempDir(), "Torrents"), MaxActive: 2, SeedUntil: "done"}
	m := New(testDB(t, stateDir), func() (Engine, error) {
		calls++
		if calls > len(out) {
			t.Fatalf("fabrique appelée %d fois", calls)
		}
		switch v := out[calls-1].(type) {
		case error:
			return nil, v
		case *fakeEngine:
			return v, nil
		}
		return nil, nil
	}, func() Config { return cfg })
	m.load()
	return m, &calls
}

func TestEngineLazy(t *testing.T) {
	e := newFakeEngine()
	dir := t.TempDir()
	m, calls := factoryEnv(t, dir, e)
	if *calls != 0 {
		t.Fatal("moteur créé sans torrent")
	}
	m.RestartEngine() // réglages changés sans moteur : rien à faire
	if *calls != 0 {
		t.Fatal("moteur créé par RestartEngine sans torrent")
	}
	if _, err := m.add(AddIn{Torrent: fakeTorrent(hashA, "A", false, 10)}); err != nil {
		t.Fatal(err)
	}
	if *calls != 1 {
		t.Fatalf("fabrique appelée %d fois", *calls)
	}
	m.save()

	// Au démarrage suivant, la liste n'est pas vide : moteur créé tout de suite.
	m2, calls2 := factoryEnv(t, dir, newFakeEngine())
	if *calls2 != 1 || m2.items[0].h == nil {
		t.Fatalf("redémarrage de l'appli : %d appels, %+v", *calls2, m2.items[0])
	}
}

func TestEngineFailureRetry(t *testing.T) {
	stateDir := t.TempDir()
	m, _ := factoryEnv(t, stateDir, newFakeEngine())
	m.add(AddIn{Torrent: fakeTorrent(hashA, "A", false, 10)})
	m.save()

	// Port pris au démarrage : torrents en erreur, ajout refusé avec la cause.
	e := newFakeEngine()
	m2, calls := factoryEnv(t, stateDir, errors.New("port 6881 pris"), errors.New("toujours pris"), e)
	m2.tick(time.Now())
	if r := m2.rows()[0]; r.State != StateError || !strings.Contains(r.Error, "port 6881 pris") {
		t.Fatalf("ligne : %+v", r)
	}
	if _, err := m2.add(AddIn{Torrent: fakeTorrent(hashB, "B", false, 10)}); !errors.Is(err, errNoEngine) || !strings.Contains(err.Error(), "toujours pris") {
		t.Fatalf("ajout : %v", err)
	}
	// « Reprendre » réessaie : le moteur démarre et recharge toute la liste.
	if err := m2.resume(hashA); err != nil {
		t.Fatal(err)
	}
	if *calls != 3 || m2.items[0].h == nil || e.get(hashA) == nil {
		t.Fatalf("après reprise : %d appels, %+v", *calls, m2.items[0])
	}
}

func TestRestartEngine(t *testing.T) {
	e1, e2 := newFakeEngine(), newFakeEngine()
	m, calls := factoryEnv(t, t.TempDir(), e1, e2)
	m.add(AddIn{Torrent: fakeTorrent(hashA, "A", false, 10)})
	m.add(AddIn{Torrent: fakeTorrent(hashB, "B", false, 10), Paused: true})
	now := time.Now()
	m.tick(now)
	e1.get(hashA).set(func(s *HandleStats) { s.Rx, s.Tx = 7, 3 })
	m.tick(now.Add(tickEvery))

	m.RestartEngine()
	if !e1.closed || *calls != 2 {
		t.Fatalf("ancien moteur fermé %v, %d appels", e1.closed, *calls)
	}
	if e2.get(hashA) == nil || e2.get(hashB) == nil {
		t.Fatal("torrents pas rechargés dans le nouveau moteur")
	}
	m.tick(now.Add(2 * tickEvery))
	if got := e2.get(hashA).curMode(); got != ModeDownload {
		t.Errorf("mode de A : %v", got)
	}
	if got := e2.get(hashB).curMode(); got != ModeStopped {
		t.Errorf("mode de B (en pause) : %v", got)
	}
	ra := m.rows()[0]
	if ra.State != StateDownloading || ra.Uploaded != 3 {
		t.Errorf("A après redémarrage : %+v", ra)
	}
	if r := m.items[0].record(); r.Rx != 7 || r.Tx != 3 {
		t.Errorf("cumuls perdus : %+v", r)
	}
}

// Vérification demandée : même en pause, le torrent est chargé sans échange (ModeCheck) jusqu'à la fin,
// puis reprend son état ; un fichier manquant fait repartir le téléchargement.
func TestRecheck(t *testing.T) {
	v := newEnv(t, t.TempDir(), newFakeEngine())
	v.add(AddIn{Torrent: fakeTorrent(hashA, "A", false, 1000)})
	if err := v.m.recheck(hashB); !errors.Is(err, errNotFound) {
		t.Fatalf("inconnu : %v", err)
	}
	a := v.e.get(hashA)
	a.finish()
	v.tick()
	if err := v.m.recheck(hashA); err != nil {
		t.Fatal(err)
	}
	v.tick()
	if r := v.row(hashA); r.State != StateChecking || a.curMode() != ModeCheck {
		t.Fatalf("pendant la vérification : %s, mode %d", r.State, a.curMode())
	}
	// fin de la vérification : un fichier manquait
	a.set(func(s *HandleStats) { s.Rechecking, s.Checking = false, false })
	a.mu.Lock()
	a.done[0] = 0
	a.mu.Unlock()
	v.tick()
	v.tick()
	if r := v.row(hashA); r.State != StateDownloading || r.Completed != "" || a.curMode() != ModeDownload {
		t.Fatalf("après la vérification : %+v, mode %d", r, a.curMode())
	}

	// avant les métadonnées : refusé
	v.add(AddIn{Source: hashC})
	if err := v.m.recheck(hashC); !errors.Is(err, errConflict) {
		t.Fatalf("sans métadonnées : %v", err)
	}
}

// Durées et moyennes : comptées dans l'état du relevé précédent, gardées d'une session à l'autre.
func TestTimes(t *testing.T) {
	dir := t.TempDir()
	v := newEnv(t, dir, newFakeEngine())
	v.add(AddIn{Torrent: fakeTorrent(hashA, "A", false, 1000)})
	a := v.e.get(hashA)
	v.tick()
	for i := 1; i <= 4; i++ { // 2 s de téléchargement
		a.set(func(s *HandleStats) { s.Rx, s.Wasted = int64(i)*100, 7 })
		v.tick()
	}
	r := v.row(hashA)
	if r.DownTime != 2 || r.Received != 400 || r.AvgDown != 200 || r.Wasted != 7 || r.MaxDown <= 0 || r.LastActive == "" {
		t.Fatalf("pendant le téléchargement : %+v", r)
	}
	a.finish()
	a.set(func(s *HandleStats) { s.Tx = 300 })
	v.tick() // passe en seed
	v.tick()
	v.tick()
	r = v.row(hashA)
	if r.DownTime != 2.5 || r.SeedTime != 1 || r.AvgUp != 300/3.5 {
		t.Fatalf("en seed : down %g, seed %g, avgUp %g", r.DownTime, r.SeedTime, r.AvgUp)
	}
	v.m.Stop(t.Context())
	v2 := newEnv(t, dir, newFakeEngine())
	v2.tick()
	if r2 := v2.row(hashA); r2.DownTime != r.DownTime || r2.SeedTime != r.SeedTime || r2.Wasted != 7 || r2.MaxDown != r.MaxDown || r2.LastActive == "" {
		t.Fatalf("après redémarrage : %+v", r2)
	}
}
