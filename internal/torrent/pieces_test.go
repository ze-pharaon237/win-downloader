package torrent

import (
	"path/filepath"
	"slices"
	"sync"
	"testing"

	g "github.com/anacrolix/generics"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"

	"ngblays-downloader/internal/store"
)

var testDBs sync.Map // clé (dossier du test) → *store.DB, partagée entre deux démarrages du module

// testDB : la base data.db d'un test ; key "" : pas de base (rien n'est enregistré).
func testDB(t *testing.T, key string) *store.DB {
	t.Helper()
	if key == "" {
		return nil
	}
	if db, ok := testDBs.Load(key); ok {
		return db.(*store.DB)
	}
	db, err := store.Open(filepath.Join(t.TempDir(), store.FileName))
	if err != nil {
		t.Fatal(err)
	}
	testDBs.Store(key, db)
	t.Cleanup(func() { testDBs.Delete(key); db.Close() })
	return db
}

func TestPieceStore(t *testing.T) {
	db := testDB(t, t.Name())
	var ih, other metainfo.Hash
	ih[0], other[0] = 1, 2
	pk := func(h metainfo.Hash, i int) metainfo.PieceKey { return metainfo.PieceKey{InfoHash: h, Index: i} }
	stored := func(h metainfo.Hash) int {
		var n int
		db.QueryRow("SELECT count(*) FROM pieces WHERE infohash = ?", h.HexString()).Scan(&n)
		return n
	}
	p := newPieceStore(db)

	// pièce complète : visible tout de suite, écrite seulement au Checkpoint (après ses données)
	p.Set(pk(ih, 0), g.Some(true))
	p.Set(pk(ih, 1), g.Some(true))
	if c, _ := p.Get(pk(ih, 0)); !c.Ok || !c.Complete {
		t.Fatalf("Get après Set : %+v", c)
	}
	if n := stored(ih); n != 0 {
		t.Fatalf("%d pièce(s) écrite(s) avant le Checkpoint", n)
	}
	if err := p.Checkpoint([]metainfo.PieceKey{pk(ih, 0)}); err != nil {
		t.Fatal(err)
	}
	if n := stored(ih); n != 1 {
		t.Fatalf("Checkpoint : %d pièce(s) en base", n)
	}
	// incomplète : écrite tout de suite ; inconnue : oubliée
	p.Set(pk(ih, 2), g.Some(false))
	p.Set(pk(ih, 3), g.Some(true))
	p.Set(pk(ih, 3), g.None[bool]())
	if c, _ := p.Get(pk(ih, 3)); c.Ok {
		t.Fatalf("pièce oubliée encore connue : %+v", c)
	}
	p.Set(pk(other, 0), g.Some(true))

	// Close écrit ce qui attend ; une nouvelle instance (redémarrage) relit tout de la base
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	p2 := newPieceStore(db)
	var got []storage.Completion
	for c := range storage.GetPieceCompletionRange(p2, ih, 0, 5) {
		got = append(got, c)
	}
	want := []storage.Completion{{Ok: true, Complete: true}, {Ok: true, Complete: true}, {Ok: true}, {}, {}}
	if !slices.Equal(got, want) {
		t.Fatalf("GetRange : %+v", got)
	}
	if c, _ := p2.Get(pk(ih, 2)); !c.Ok || c.Complete {
		t.Fatalf("pièce incomplète : %+v", c)
	}

	// torrent retiré : ses pièces sont oubliées, pas celles des autres
	p2.Set(pk(ih, 4), g.Some(true))
	if err := p2.DeleteTorrent(ih); err != nil {
		t.Fatal(err)
	}
	p2.Close()
	if stored(ih) != 0 || stored(other) != 1 {
		t.Fatalf("après DeleteTorrent : %d et %d pièce(s)", stored(ih), stored(other))
	}
	if c, _ := p2.Get(pk(ih, 4)); c.Ok {
		t.Fatal("pièce en attente d'un torrent retiré encore connue")
	}
}
