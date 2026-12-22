package downloader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ngblays-downloader/internal/core"
)

type nopEmitter struct {
	mu   sync.Mutex
	last any
}

func (e *nopEmitter) Emit(_ string, data any) { e.mu.Lock(); e.last = data; e.mu.Unlock() }

func expectedSHA(size int64) string {
	h := sha256.New()
	buf := make([]byte, 0, 1<<20)
	for off := int64(0); off < size; off++ {
		buf = append(buf, contentAt(off))
		if len(buf) == cap(buf) {
			h.Write(buf)
			buf = buf[:0]
		}
	}
	h.Write(buf)
	return hex.EncodeToString(h.Sum(nil))
}

// testServer sert /dev/testfile ; mode permet de simuler un lien mort (404) ou une page HTML.
type testServer struct {
	*httptest.Server
	mode atomic.Value // "ok" | "404" | "html"
}

func newTestServer(t *testing.T) *testServer {
	ts := &testServer{}
	ts.mode.Store("ok")
	ts.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch ts.mode.Load().(string) {
		case "404":
			http.NotFound(w, r)
		case "html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte("<html>session expirée</html>"))
		default:
			testFile(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func newModule(t *testing.T, dir string, maxActive int) (*Module, func()) {
	cfg := Config{Dir: dir, Connections: 4, Parts: 8, MaxActive: maxActive, StateFile: filepath.Join(dir, "state.json")}
	return startModule(t, cfg, &nopEmitter{})
}

// startModule démarre un module et renvoie stop, qui le ferme comme l'appli (annulation puis Stop).
// stop est aussi appelé à la fin du test, avant la suppression de t.TempDir (nettoyages en ordre
// inverse) : sinon le journal, le fichier d'état ou un téléchargement qui se termine écrivent encore
// dans le dossier pendant sa suppression (« directory not empty »).
func startModule(t *testing.T, cfg Config, emit core.Emitter) (*Module, func()) {
	t.Helper()
	return startModuleWith(t, New(func() Config { return cfg }), emit)
}

// startModuleWith : comme startModule, pour un module déjà créé (et branché : SetTorrent…).
func startModuleWith(t *testing.T, m *Module, emit core.Emitter) (*Module, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	if err := m.Start(ctx, emit); err != nil {
		cancel()
		t.Fatal(err)
	}
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			sctx, scancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer scancel()
			m.Stop(sctx)
			if sctx.Err() != nil {
				t.Error("Stop : délai dépassé, des goroutines tournent encore")
			}
		})
	}
	t.Cleanup(stop)
	return m, stop
}

func waitState(t *testing.T, m *Module, id string, want func(State) bool, timeout time.Duration) Snapshot {
	t.Helper()
	d, err := m.find(id)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(timeout)
	for {
		s := d.snapshot(0)
		if want(s.State) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("délai dépassé, état %s (%s)", s.State, s.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func is(states ...State) func(State) bool {
	return func(s State) bool {
		for _, x := range states {
			if s == x {
				return true
			}
		}
		return false
	}
}

// Téléchargement complet : coupures simulées, parties, vol de travail ; contenu identique octet pour octet.
func TestDownloadWithDropsAndSplits(t *testing.T) {
	ts := newTestServer(t)
	dir := t.TempDir()
	m, _ := newModule(t, dir, 3)
	m.jr.configure(true, "debug", filepath.Join(dir, "logs"))
	const size = 64_000_000
	// 4 connexions pour 2 parties : deux connexions n'ont rien au départ et doivent partager (vol de travail)
	id, err := m.start(StartRequest{URL: ts.URL + "/dev/testfile?size=64MB&rate=10MB&fail=1", Connections: 4, Parts: 2})
	if err != nil {
		t.Fatal(err)
	}
	s := waitState(t, m, id, is(Done, Failed), 60*time.Second)
	if s.State != Done {
		t.Fatalf("état final %s (%s)", s.State, s.Error)
	}
	if s.Received != size || s.SHA256 != expectedSHA(size) {
		t.Fatalf("reçu %d octets, sha %s", s.Received, s.SHA256)
	}
	if s.Splits == 0 {
		t.Error("aucun partage de partie : le vol de travail n'a pas fonctionné")
	}
	if _, err := os.Stat(s.Path); err != nil {
		t.Fatalf("fichier final absent : %v", err)
	}
	t.Logf("ok : %d parties, %d partages, %d reprises, %.1fs", s.Parts, s.Splits, s.Drops, s.Elapsed)

	// journal : écrit par lots, relu par Log
	time.Sleep(2 * journalBatch)
	var all strings.Builder
	for _, e := range m.jr.read(id, journalRead) {
		all.WriteString(e.M + "\n")
	}
	for _, want := range []string{"Interrogation du serveur", "Partage", "Écriture forcée", "Terminé"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("journal sans « %s »", want)
		}
	}
	if err := m.remove(id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.jr.path(id)); !os.IsNotExist(err) {
		t.Error("le journal doit être supprimé avec la ligne")
	}
}

// Fermeture en plein téléchargement, raccord abîmé exprès, réouverture : reprise exacte et fichier intact.
func TestResumeAfterRestart(t *testing.T) {
	ts := newTestServer(t)
	dir := t.TempDir()
	const size = 48_000_000
	m, stop := newModule(t, dir, 3)
	id, _ := m.start(StartRequest{URL: ts.URL + "/dev/testfile?size=48MB&rate=6MB&fail=0", Connections: 4, Parts: 6})
	waitState(t, m, id, is(Downloading), 10*time.Second)
	time.Sleep(1200 * time.Millisecond)
	stop() // fermeture de l'appli

	d, _ := m.find(id)
	s := d.snapshot(0)
	if s.State != Paused || s.Received == 0 || s.Received >= size {
		t.Fatalf("après fermeture : %s, %d octets", s.State, s.Received)
	}
	// données « jamais arrivées sur le disque » juste avant un point d'arrêt
	for _, g := range s.Segments {
		if !g.Done && g.Pos-g.Start > 100_000 {
			f, _ := os.OpenFile(s.Part, os.O_RDWR, 0)
			f.WriteAt(make([]byte, 32<<10), g.Pos-40_000)
			f.Close()
			break
		}
	}

	m2, _ := newModule(t, dir, 3) // réouverture : relit le fichier d'état
	if got := m2.snapshots(); len(got) != 1 || got[0].State != Paused {
		t.Fatalf("liste rechargée : %+v", got)
	}
	if err := m2.resume(id, ""); err != nil {
		t.Fatal(err)
	}
	f := waitState(t, m2, id, is(Done, Failed), 60*time.Second)
	if f.State != Done {
		t.Fatalf("état final %s (%s)", f.State, f.Error)
	}
	if f.SHA256 != expectedSHA(size) {
		t.Fatal("fichier corrompu après reprise")
	}
	if !strings.Contains(f.Notice, "douteux") {
		t.Errorf("le raccord abîmé n'a pas été détecté : %q", f.Notice)
	}
	t.Logf("ok, notice : %s", f.Notice)
}

// Lien mort pendant la pause → échec « link » ; un nouveau lien vers le même fichier termine le travail.
func TestDeadLinkThenNewLink(t *testing.T) {
	ts := newTestServer(t)
	m, _ := newModule(t, t.TempDir(), 3)
	const size = 32_000_000
	id, _ := m.start(StartRequest{URL: ts.URL + "/dev/testfile?size=32MB&rate=5MB&fail=0"})
	waitState(t, m, id, is(Downloading), 10*time.Second)
	time.Sleep(500 * time.Millisecond)
	m.pause(id)
	waitState(t, m, id, is(Paused), 5*time.Second)

	for _, mode := range []string{"404", "html"} {
		ts.mode.Store(mode)
		m.resume(id, "")
		s := waitState(t, m, id, is(Failed, Done), 10*time.Second)
		if s.State != Failed || s.ErrorKind != KindLink {
			t.Fatalf("%s : état %s, type %q (%s)", mode, s.State, s.ErrorKind, s.Error)
		}
	}
	// nouveau lien, mais vers un autre fichier (taille différente) : refusé
	ts.mode.Store("ok")
	m.resume(id, ts.URL+"/dev/testfile?size=33MB&rate=5MB&fail=0")
	if s := waitState(t, m, id, is(Failed, Done), 10*time.Second); s.ErrorKind != KindLink {
		t.Fatalf("taille différente acceptée : %s", s.State)
	}
	// bon nouveau lien
	m.resume(id, ts.URL+"/dev/testfile?size=32MB&rate=20MB&fail=0&v=2")
	s := waitState(t, m, id, is(Failed, Done), 30*time.Second)
	if s.State != Done || s.SHA256 != expectedSHA(size) {
		t.Fatalf("après nouveau lien : %s (%s)", s.State, s.Error)
	}
}

// File d'attente : au plus maxActive en même temps ; suppression avec ou sans le fichier.
func TestQueueAndRemove(t *testing.T) {
	ts := newTestServer(t)
	m, _ := newModule(t, t.TempDir(), 1)
	a, _ := m.start(StartRequest{URL: ts.URL + "/dev/testfile?size=8MB&rate=8MB&fail=0"})
	b, _ := m.start(StartRequest{URL: ts.URL + "/dev/testfile?size=8MB&rate=8MB&fail=0&b", IfExists: IfExistsRename})
	db, _ := m.find(b)
	if st := db.snapshot(0).State; st != Queued {
		t.Fatalf("second téléchargement : %s, attendu queued", st)
	}
	sa := waitState(t, m, a, is(Done), 30*time.Second)
	sb := waitState(t, m, b, is(Done), 30*time.Second)

	if err := m.remove(a, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sa.Path); err != nil {
		t.Error("retirer de la liste ne doit pas supprimer le fichier")
	}
	if err := m.remove(b, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sb.Path); !os.IsNotExist(err) {
		t.Error("le fichier aurait dû être supprimé")
	}
	if len(m.snapshots()) != 0 {
		t.Error("liste non vide")
	}
}

func TestStartMany(t *testing.T) {
	ts := newTestServer(t)
	m, _ := newModule(t, t.TempDir(), 1)
	ok := ts.URL + "/dev/testfile?size=2MB&rate=8MB&fail=0"
	if _, err := m.startMany([]string{ok, "ftp://x/y"}, 0, 0, "", 0); err == nil || !strings.Contains(err.Error(), "lien 2") {
		t.Fatalf("lien invalide non signalé : %v", err)
	}
	if n := len(m.snapshots()); n != 0 {
		t.Fatalf("%d téléchargement(s) lancé(s) malgré un lien invalide", n)
	}
	ids, err := m.startMany([]string{ok + "&a", ok + "&b", ok + "&c"}, 2, 4, IfExistsRename, 0)
	if err != nil || len(ids) != 3 {
		t.Fatalf("lot refusé : %v", err)
	}
	for _, id := range ids {
		s := waitState(t, m, id, is(Done), 30*time.Second)
		if s.Connections != 2 {
			t.Errorf("%s : %d connexions, attendu 2", id, s.Connections)
		}
	}
}

// Fichier déjà présent : attente d'une décision, puis copie numérotée ou remplacement.
func TestExisting(t *testing.T) {
	ts := newTestServer(t)
	dir := t.TempDir()
	m, _ := newModule(t, dir, 2)
	u := ts.URL + "/dev/testfile?size=2MB&rate=16MB&fail=0"
	a, _ := m.start(StartRequest{URL: u})
	first := waitState(t, m, a, is(Done), 30*time.Second)

	b, _ := m.start(StartRequest{URL: u})
	waitState(t, m, b, is(Exists), 10*time.Second)
	if ok, _ := m.fileExists(b); ok {
		t.Error("le fichier d'un autre téléchargement ne doit pas être proposé à la suppression")
	}
	if err := m.resolve(b, IfExistsRename); err != nil {
		t.Fatal(err)
	}
	if s := waitState(t, m, b, is(Done), 30*time.Second); s.Path == first.Path {
		t.Errorf("rename : même chemin %s", s.Path)
	}

	os.WriteFile(first.Path, []byte("ancien"), 0o644)
	c, _ := m.start(StartRequest{URL: u, IfExists: IfExistsReplace})
	sc := waitState(t, m, c, is(Done), 30*time.Second)
	if sc.Path != first.Path {
		t.Errorf("replace : %s, attendu %s", sc.Path, first.Path)
	}
	if st, _ := os.Stat(first.Path); st == nil || st.Size() != sc.Size {
		t.Error("replace : le fichier n'a pas été remplacé")
	}
	if ok, _ := m.fileExists(c); !ok {
		t.Error("fileExists : le fichier terminé existe")
	}
}

func TestSanitize(t *testing.T) {
	for in, want := range map[string]string{`a/b\c.txt`: "c.txt", `x<y>.zip`: "x_y_.zip", ` . `: "telechargement"} {
		if got := sanitize(in); got != want {
			t.Errorf("sanitize(%q) = %q, attendu %q", in, got, want)
		}
	}
}

// Plafond propre à un téléchargement, puis plafond global : la durée suit le plafond.
func TestLimit(t *testing.T) {
	ts := newTestServer(t)
	m, _ := newModule(t, t.TempDir(), 2)
	u := ts.URL + "/dev/testfile?size=6MB&rate=64MB&fail=0"
	t0 := time.Now()
	id, err := m.start(StartRequest{URL: u + "&a", Connections: 3, LimitMBps: 3})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, m, id, is(Done), 30*time.Second)
	if d := time.Since(t0); d < 1500*time.Millisecond { // 6 Mo à 3 Mo/s ≈ 2 s (moins l'avance du seau)
		t.Errorf("plafond par téléchargement ignoré : 6 Mo en %v", d)
	}
	if err := m.setLimit(id, -1); err == nil {
		t.Error("plafond négatif accepté")
	}

	m.lim.set(3e6) // plafond global
	t0 = time.Now()
	id, _ = m.start(StartRequest{URL: u + "&b", Connections: 3, IfExists: IfExistsRename})
	waitState(t, m, id, is(Done), 30*time.Second)
	if d := time.Since(t0); d < 1500*time.Millisecond {
		t.Errorf("plafond global ignoré : 6 Mo en %v", d)
	}
}

// Fermeture pendant un téléchargement, puis redémarrage avec reprise automatique.
func TestResumeOnStart(t *testing.T) {
	ts := newTestServer(t)
	dir := t.TempDir()
	cfg := Config{Dir: dir, Connections: 2, Parts: 4, MaxActive: 1, StateFile: filepath.Join(dir, "state.json")}
	m, stop := startModule(t, cfg, &nopEmitter{})
	u := ts.URL + "/dev/testfile?size=8MB&rate=2MB&fail=0"
	a, _ := m.start(StartRequest{URL: u + "&a"}) // en cours à la fermeture
	b, _ := m.start(StartRequest{URL: u + "&b"}) // en attente à la fermeture
	c, _ := m.start(StartRequest{URL: u + "&c"}) // mis en pause par l'utilisateur : pas de reprise
	m.pause(c)
	waitState(t, m, a, is(Downloading), 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	stop()

	cfg.ResumeOnStart = true
	m2, _ := startModule(t, cfg, &nopEmitter{})
	waitState(t, m2, a, is(Checking, Downloading, Verifying, Done), resumeDelay+5*time.Second)
	waitState(t, m2, b, is(Queued, Probing, Downloading, Done), 5*time.Second)
	if s := waitState(t, m2, c, is(Paused), time.Second); s.Interrupted {
		t.Error("pause voulue marquée comme interrompue")
	}
}

// Fichier d'état abîmé (écriture interrompue) : la copie .bak prend le relais.
func TestStateBackup(t *testing.T) {
	p := filepath.Join(t.TempDir(), "downloads.json")
	if err := writeState(p, []record{{ID: "abc", URL: "https://x/y", State: Done}}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(p, []byte(`{"version":1,"downloads":[{"id":"ab`), 0o644)
	list, err := loadState(p)
	if err != nil || len(list) != 1 || list[0].ID != "abc" {
		t.Fatalf("copie .bak non relue : %v (%d)", err, len(list))
	}
	if err := writeState(p, nil); err != nil { // réécriture sur place, plus courte
		t.Fatal(err)
	}
	if list, err := loadState(p); err != nil || len(list) != 0 {
		t.Fatalf("réécriture : %v (%d)", err, len(list))
	}
}
