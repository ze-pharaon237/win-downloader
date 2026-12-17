package downloader

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"

	"ngblays-downloader/internal/core"
)

// Chaque route /api/downloads/{id}/… doit déclarer et lire son paramètre id.
func TestRoutesPathID(t *testing.T) {
	_, api := humatest.New(t)
	m := New(func() Config { return Config{Dir: t.TempDir()} })
	m.Routes(core.HTTP{API: api, Mux: http.NewServeMux()})

	n := 0
	for path, item := range api.OpenAPI().Paths {
		if !strings.Contains(path, "{id}") {
			continue
		}
		for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Delete, item.Patch} {
			if op == nil {
				continue
			}
			n++
			ok := false
			for _, p := range op.Parameters {
				ok = ok || (p.In == "path" && p.Name == "id")
			}
			if !ok {
				t.Errorf("%s %s : paramètre de chemin id non déclaré", op.Method, path)
			}
		}
	}
	if n == 0 {
		t.Fatal("aucune route {id} trouvée")
	}

	// l'id doit arriver jusqu'au module : l'erreur d'un id inconnu le cite
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/downloads/abc123/resolve", map[string]string{"action": "rename"}},
		{http.MethodPut, "/api/downloads/abc123/limit", map[string]int{"limitMBps": 5}},
		{http.MethodPost, "/api/downloads/abc123/pause", nil},
	} {
		args := []any{}
		if c.body != nil {
			args = append(args, c.body)
		}
		r := api.Do(c.method, c.path, args...).Result()
		b, _ := io.ReadAll(r.Body)
		if r.StatusCode != http.StatusNotFound || !strings.Contains(string(b), "abc123") {
			t.Errorf("%s %s : %d %s (attendu 404 citant abc123)", c.method, c.path, r.StatusCode, b)
		}
	}
}

type recEmitter struct {
	mu  sync.Mutex
	evs []SnapshotEvent
}

func (r *recEmitter) Emit(name string, data any) {
	if e, ok := data.(SnapshotEvent); ok && name == EventSnapshot {
		r.mu.Lock()
		r.evs = append(r.evs, e)
		r.mu.Unlock()
	}
}

// Pendant un téléchargement, les instantanés partiels ne renvoient pas l'historique.
func TestSnapshotPartial(t *testing.T) {
	ts := newTestServer(t)
	dir := t.TempDir()
	cfg := Config{Dir: dir, Connections: 2, Parts: 4, MaxActive: 2, StateFile: filepath.Join(dir, "state.json")}
	rec := &recEmitter{}
	m, _ := startModule(t, cfg, rec)
	u := ts.URL + "/dev/testfile?fail=0"
	a, _ := m.start(StartRequest{URL: u + "&size=1MB&rate=8MB&a"})
	waitState(t, m, a, is(Done), 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	rec.mu.Lock()
	rec.evs = nil
	rec.mu.Unlock()
	b, _ := m.start(StartRequest{URL: u + "&size=8MB&rate=4MB&b"})
	waitState(t, m, b, is(Done), 15*time.Second)
	time.Sleep(300 * time.Millisecond)

	rec.mu.Lock()
	defer rec.mu.Unlock()
	partial, full, lastB := 0, 0, State("")
	for _, e := range rec.evs {
		if e.Full {
			full++
		} else {
			partial++
		}
		for _, s := range e.Downloads {
			if s.ID == a && !e.Full {
				t.Fatalf("instantané partiel avec le téléchargement terminé %s", a)
			}
			if s.ID == b {
				lastB = s.State
			}
		}
	}
	if partial == 0 || full == 0 {
		t.Fatalf("instantanés : %d partiels, %d complets (attendu des deux)", partial, full)
	}
	if lastB != Done {
		t.Fatalf("dernier état envoyé pour %s : %q, attendu done", b, lastB)
	}
	if l := (SnapshotEvent{Downloads: []Snapshot{{Conns: []ConnSnap{}, Segments: []SegSnap{}}}}).Light().(SnapshotEvent); l.Downloads[0].Conns != nil || l.Downloads[0].Segments != nil {
		t.Fatal("Light garde conns/segments")
	}
}
