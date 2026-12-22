package downloader

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTorrents : module torrent simulé, garde ce qu'on lui envoie.
type fakeTorrents struct {
	mu    sync.Mutex
	srcs  []string
	metas [][]byte
}

func (f *fakeTorrents) add(src string, meta []byte) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if src == "magnet:?xt=urn:btih:bad" {
		return "", false, errors.New("lien magnet illisible")
	}
	exists := len(f.srcs) > 0 && src != "" && f.srcs[len(f.srcs)-1] == src
	f.srcs, f.metas = append(f.srcs, src), append(f.metas, meta)
	return "0123456789abcdef0123456789abcdef01234567", exists, nil
}

func (f *fakeTorrents) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.srcs)
}

const torrentBody = "d8:announce30:udp://tracker.example:80/annonce4:infod4:name3:abc12:piece lengthi16384e6:pieces0:ee"

// serveur de .torrent : /x.torrent (par le nom), /dl?id=1 (par le type annoncé)
func torrentServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dl" {
			w.Header().Set("Content-Type", "application/x-bittorrent")
			w.Header().Set("Content-Disposition", `attachment; filename="film.bin"`)
		}
		http.ServeContent(w, r, filepath.Base(r.URL.Path), time.Time{}, strings.NewReader(torrentBody))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func torrentModule(t *testing.T, dir, mode string, f *fakeTorrents) *Module {
	cfg := Config{Dir: dir, Connections: 2, Parts: 2, MaxActive: 2, StateFile: filepath.Join(dir, "state.json"), TorrentLinks: mode}
	m := New(func() Config { return cfg })
	if f != nil {
		m.SetTorrent(f.add)
	}
	startModuleWith(t, m, &nopEmitter{})
	return m
}

func TestTorrentLinkSend(t *testing.T) {
	srv, f, dir := torrentServer(t), &fakeTorrents{}, t.TempDir()
	m := torrentModule(t, dir, TorrentLinksSend, f)
	for _, u := range []string{srv.URL + "/x.torrent", srv.URL + "/dl?id=1"} {
		id, err := m.start(StartRequest{URL: u})
		if err != nil {
			t.Fatal(err)
		}
		s := waitState(t, m, id, is(Sent, Failed, Done), 10*time.Second)
		if s.State != Sent || s.TorrentID == "" {
			t.Fatalf("%s : état %s (%s), torrentId %q", u, s.State, s.Error, s.TorrentID)
		}
	}
	if f.count() != 2 || string(f.metas[0]) != torrentBody || f.srcs[0] != "" {
		t.Errorf("module torrent : %d envoi(s), %q", f.count(), f.srcs)
	}
	es, _ := os.ReadDir(dir) // le fichier d'état (et sa copie) seulement : rien n'est téléchargé
	for _, e := range es {
		if !strings.HasPrefix(e.Name(), "state.json") {
			t.Errorf("fichier écrit dans le dossier : %s", e.Name())
		}
	}
	// pas de reprise d'un téléchargement envoyé
	if err := m.resume(m.snapshots()[0].ID, ""); err == nil {
		t.Error("resume d'un téléchargement envoyé : erreur attendue")
	}
}

func TestTorrentLinkAsk(t *testing.T) {
	srv, f, dir := torrentServer(t), &fakeTorrents{}, t.TempDir()
	m := torrentModule(t, dir, TorrentLinksAsk, f)
	a, _ := m.start(StartRequest{URL: srv.URL + "/x.torrent"})
	b, _ := m.start(StartRequest{URL: srv.URL + "/x.torrent?b"})
	waitState(t, m, a, is(TorrentAsk), 10*time.Second)
	waitState(t, m, b, is(TorrentAsk), 10*time.Second)
	if err := m.resolve(a, IfExistsRename); err == nil {
		t.Error("rename sur un fichier torrent : erreur attendue")
	}
	if err := m.resolve(a, "torrent"); err != nil {
		t.Fatal(err)
	}
	if s := waitState(t, m, a, is(Sent, Failed), 10*time.Second); s.State != Sent {
		t.Fatalf("torrent : état %s (%s)", s.State, s.Error)
	}
	if err := m.resolve(b, "download"); err != nil {
		t.Fatal(err)
	}
	s := waitState(t, m, b, is(Done, Failed), 10*time.Second)
	if s.State != Done || s.Path == "" {
		t.Fatalf("download : état %s (%s)", s.State, s.Error)
	}
	if got, _ := os.ReadFile(s.Path); string(got) != torrentBody {
		t.Error("download : contenu différent")
	}
	if f.count() != 1 {
		t.Errorf("module torrent : %d envoi(s), 1 attendu", f.count())
	}
}

func TestTorrentLinkDownloadAndNoModule(t *testing.T) {
	srv := torrentServer(t)
	for _, c := range []struct {
		mode string
		f    *fakeTorrents
	}{{TorrentLinksDownload, &fakeTorrents{}}, {TorrentLinksAsk, nil}} {
		m := torrentModule(t, t.TempDir(), c.mode, c.f)
		id, _ := m.start(StartRequest{URL: srv.URL + "/x.torrent"})
		if s := waitState(t, m, id, is(Done, Failed, TorrentAsk, Sent), 10*time.Second); s.State != Done {
			t.Errorf("%s (module : %v) : état %s, téléchargement normal attendu", c.mode, c.f != nil, s.State)
		}
		if c.f != nil && c.f.count() != 0 {
			t.Errorf("%s : rien ne doit partir au module torrent", c.mode)
		}
	}
}

func TestMagnetLinks(t *testing.T) {
	f := &fakeTorrents{}
	m := torrentModule(t, t.TempDir(), TorrentLinksDownload, f) // les magnets vont au module quel que soit le réglage
	ids, err := m.startMany([]string{"magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Ubuntu", "magnet:?xt=urn:btih:bad"}, 0, 0, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if s := waitState(t, m, ids[0], is(Sent, Failed), time.Second); s.State != Sent || s.Name != "Ubuntu" {
		t.Errorf("magnet : état %s, nom %q", s.State, s.Name)
	}
	if s := waitState(t, m, ids[1], is(Sent, Failed), time.Second); s.State != Failed || s.ErrorKind != KindLink {
		t.Errorf("magnet refusé : état %s (%s)", s.State, s.ErrorKind)
	}

	// sans module torrent : refusé d'emblée, rien n'est lancé
	m2 := torrentModule(t, t.TempDir(), TorrentLinksAsk, nil)
	if _, err := m2.startMany([]string{"https://example.com/a.zip", "magnet:?xt=urn:btih:x"}, 0, 0, "", 0); err == nil || len(m2.snapshots()) != 0 {
		t.Errorf("magnet sans module torrent : %v, %d téléchargement(s)", err, len(m2.snapshots()))
	}
}

func TestMagnetName(t *testing.T) {
	for in, want := range map[string]string{
		"magnet:?xt=urn:btih:0123456789abcdef&dn=Mon+film": "Mon film",
		"magnet:?xt=urn:btih:0123456789abcdef":             "magnet 0123456789ab",
		"magnet:":                                          "magnet",
	} {
		if got := magnetName(in); got != want {
			t.Errorf("magnetName(%q) = %q, attendu %q", in, got, want)
		}
	}
}
