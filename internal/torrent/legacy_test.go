package torrent

import (
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/anacrolix/torrent/metainfo"
	"go.etcd.io/bbolt"
)

// Ancien dossier torrents\ (v2.1) : liste, .torrent, listes de trackers (ancien format), pièces de la
// base bolt, journaux du moteur déplacés dans logs\, puis dossier supprimé.
func TestImportLegacy(t *testing.T) {
	root := t.TempDir()
	dir, logs := filepath.Join(root, "torrents"), filepath.Join(root, "logs")
	os.MkdirAll(filepath.Join(dir, "meta"), 0o755)
	os.MkdirAll(filepath.Join(dir, "journaux"), 0o755)
	os.WriteFile(filepath.Join(dir, "torrents.json"), []byte(`{"version":1,"torrents":[
		{"id":"`+hashA+`","magnet":"magnet:?xt=urn:btih:`+hashA+`","name":"A","dir":"D:\\T","added":"2026-12-20T10:00:00Z","chosen":true,"paused":true,"rx":42},
		{"id":"`+hashB+`","magnet":"","name":"B","dir":"D:\\T","added":"2026-12-20T11:00:00Z","chosen":true,"paused":false}]}`), 0o644)
	os.WriteFile(filepath.Join(dir, "meta", hashA+".torrent"), []byte("d4:infod4:name1:Aee"), 0o644)
	os.WriteFile(filepath.Join(dir, "trackerlist.json"), []byte(`{"url":"https://x.example/l.txt","trackers":["udp://a.example:1/announce","udp://b.example:2/announce"],"fetchedAt":"2026-12-21T10:00:00Z","busy":true}`), 0o644)
	os.WriteFile(filepath.Join(dir, "journaux", "torrents-20261220-100000.jsonl"), []byte("{}\n"), 0o644)

	ihA, _ := hex.DecodeString(hashA)
	bdb, err := bbolt.Open(filepath.Join(dir, legacyBolt), 0o600, nil)
	if err != nil {
		t.Fatal(err)
	}
	bdb.Update(func(tx *bbolt.Tx) error {
		c, _ := tx.CreateBucketIfNotExists([]byte("completion"))
		b, _ := c.CreateBucketIfNotExists(ihA)
		for i, v := range []string{"c", "c", "i"} {
			var k [4]byte
			binary.BigEndian.PutUint32(k[:], uint32(i))
			b.Put(k[:], []byte(v))
		}
		return nil
	})
	bdb.Close()

	db := testDB(t, t.Name())
	n, err := ImportLegacy(db, dir, logs)
	if err != nil || n != 2 {
		t.Fatalf("ImportLegacy = %d, %v", n, err)
	}
	recs, err := readRecords(db)
	if err != nil || len(recs) != 2 || recs[0].ID != hashA || recs[0].Rx != 42 || !recs[0].Paused || recs[1].Name != "B" {
		t.Fatalf("liste : %+v, %v", recs, err)
	}
	if b, _ := readMeta(db, hashA); string(b) != "d4:infod4:name1:Aee" {
		t.Errorf(".torrent : %q", b)
	}
	l := newTrackerLister(db, func() []string { return []string{"https://x.example/l.txt"} }).get()
	if len(l.Lists) != 1 || len(l.Lists[0].Trackers) != 2 || l.Lists[0].FetchedAt == "" || l.Lists[0].Busy {
		t.Errorf("listes de trackers : %+v", l)
	}
	var ih metainfo.Hash
	copy(ih[:], ihA)
	p := newPieceStore(db)
	for i, want := range []bool{true, true, false} {
		if c, _ := p.Get(metainfo.PieceKey{InfoHash: ih, Index: i}); !c.Ok || c.Complete != want {
			t.Errorf("pièce %d : %+v", i, c)
		}
	}
	if _, err := os.Stat(filepath.Join(logs, "torrents-20261220-100000.jsonl")); err != nil {
		t.Error("journal du moteur non déplacé dans logs")
	}
	if HasLegacy(dir) {
		t.Error("ancien dossier non supprimé")
	}
	if n, err := ImportLegacy(db, dir, logs); n != 0 || err != nil {
		t.Errorf("deuxième import : %d, %v", n, err)
	}
}
