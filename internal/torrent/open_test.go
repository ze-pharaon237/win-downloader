package torrent

import (
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

func TestOpenArgs(t *testing.T) {
	dir := filepath.FromSlash("/dossier")
	got := OpenArgs([]string{"--autostart", "MAGNET:?xt=urn:btih:" + hashA, `"a b.torrent"`, filepath.FromSlash("/x/c.TORRENT"), "d.txt", ""}, dir)
	want := []string{"MAGNET:?xt=urn:btih:" + hashA, filepath.Join(dir, "a b.torrent"), filepath.FromSlash("/x/c.TORRENT")}
	if !slices.Equal(got, want) {
		t.Errorf("OpenArgs = %q, attendu %q", got, want)
	}
}

type countEmitter struct {
	mu sync.Mutex
	n  map[string]int
}

func (c *countEmitter) Emit(name string, _ any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n[name]++
}

func TestOpen(t *testing.T) {
	v := newEnv(t, t.TempDir(), newFakeEngine())
	em := &countEmitter{n: map[string]int{}}
	v.m.emit = em
	v.add(AddIn{Source: hashB})
	v.m.Open([]string{"magnet:?xt=urn:btih:" + hashA, "magnet:?xt=urn:btih:" + hashB, filepath.Join(t.TempDir(), "absent.torrent")})
	if em.n[EventOpened] != 1 {
		t.Errorf("événements : %v", em.n)
	}
	got := v.m.takeOpened()
	if len(got) != 3 || got[0].ID != hashA || got[0].Error != "" || got[0].Exists ||
		got[1].ID != hashB || !got[1].Exists || got[2].Error == "" || got[2].ID != "" {
		t.Errorf("résultats : %+v", got)
	}
	if again := v.m.takeOpened(); len(again) != 0 || again == nil {
		t.Errorf("résultats rendus deux fois : %+v", again)
	}
	if len(v.m.rows()) != 2 {
		t.Errorf("%d torrents", len(v.m.rows()))
	}
}
