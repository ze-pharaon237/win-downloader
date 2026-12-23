package downloader

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ngblays-downloader/internal/store"
)

var testDBs sync.Map // dossier du test → *store.DB (partagée entre deux démarrages du module)

// testDB : la base data.db d'un test, dans son propre dossier (pas dans celui des téléchargements).
func testDB(t *testing.T, key string) *store.DB {
	t.Helper()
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

func count(t *testing.T, db *store.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Seules les lignes changées sont écrites ; une ligne retirée de la liste est supprimée avec ses segments.
func TestWriteList(t *testing.T) {
	db := testDB(t, t.Name())
	saved := map[string]savedRow{}
	a := record{ID: "a", URL: "https://x/a", State: Paused, Segments: []segRecord{{Start: 0, Pos: 10, End: 100, Conn: 1}, {Start: 100, Pos: 100, End: 200, Done: true}}}
	b := record{ID: "b", URL: "https://x/b", State: Done}
	if err := writeList(db, saved, []record{a, b}); err != nil {
		t.Fatal(err)
	}
	// rien n'a changé : aucune écriture (la ligne modifiée à la main reste telle quelle)
	db.Exec(`UPDATE downloads SET record = json_set(record, '$.name', 'main') WHERE id = 'a'`)
	if err := writeList(db, saved, []record{a, b}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM downloads WHERE name = 'main'`); n != 1 {
		t.Error("une ligne inchangée a été réécrite")
	}
	// position d'un segment : seuls les segments de a sont réécrits
	a.Segments[0].Pos = 50
	if err := writeList(db, saved, []record{b, a}); err != nil { // et l'ordre change
		t.Fatal(err)
	}
	recs, err := readRecords(db)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || recs[0].ID != "b" || recs[1].ID != "a" || recs[1].Segments[0].Pos != 50 || !recs[1].Segments[1].Done {
		t.Fatalf("relu : %+v", recs)
	}
	// une ligne absente de la base sans avoir été enregistrée ici (import) n'est pas supprimée
	db.Exec(`INSERT INTO downloads(id, pos, record) VALUES ('imp', 9, '{"url":"https://x/i"}')`)
	if err := writeList(db, saved, []record{b}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "SELECT count(*) FROM downloads"); n != 2 {
		t.Errorf("%d lignes, attendu b et imp", n)
	}
	if n := count(t, db, "SELECT count(*) FROM segments"); n != 0 {
		t.Errorf("%d segment(s) restés après la suppression de a", n)
	}
}

// Journal : plafonné à journalKeep lignes par téléchargement, relu dans l'ordre, supprimé avec lui.
func TestJournalDB(t *testing.T) {
	db := testDB(t, t.Name())
	j := newJournal(db)
	now := time.Now()
	batch := map[string][]Entry{}
	for i := range journalKeep + 10 {
		batch["a"] = append(batch["a"], Entry{T: now.Add(time.Duration(i) * time.Millisecond), L: "info", M: "ligne"})
	}
	batch["a"][len(batch["a"])-1].M = "dernière"
	batch["b"] = []Entry{{T: now, L: "warn", C: 2, M: "b"}}
	j.write(batch)
	if n := count(t, db, "SELECT count(*) FROM download_log WHERE download_id = 'a'"); n != journalKeep {
		t.Errorf("%d lignes gardées, attendu %d", n, journalKeep)
	}
	es := j.read("a", 3)
	if len(es) != 3 || es[2].M != "dernière" || !es[2].T.Equal(batch["a"][len(batch["a"])-1].T) {
		t.Errorf("lecture : %+v", es)
	}
	if es := j.read("b", 10); len(es) != 1 || es[0].C != 2 || es[0].L != "warn" {
		t.Errorf("b : %+v", es)
	}
	j.remove("a")
	if n := count(t, db, "SELECT count(*) FROM download_log"); n != 1 {
		t.Errorf("%d lignes après la suppression de a", n)
	}
}

// Anciens fichiers (v2.1) : liste depuis le .bak si le fichier est abîmé, journaux, puis suppression.
func TestImportLegacy(t *testing.T) {
	dir := t.TempDir()
	state, jdir := filepath.Join(dir, "downloads.json"), filepath.Join(dir, "logs", "telechargements")
	os.MkdirAll(jdir, 0o755)
	os.WriteFile(state, []byte(`{"version":1,"downloads":[{"id":"ab`), 0o644) // écriture interrompue
	os.WriteFile(state+".bak", []byte(`{"version":1,"downloads":[
		{"id":"a1","url":"https://x/a","name":"a.bin","state":"paused","segments":[{"start":0,"pos":5,"end":10,"conn":1,"done":false}]},
		{"id":"b2","url":"https://x/b","name":"b.bin","state":"done","segments":[]}]}`), 0o644)
	os.WriteFile(filepath.Join(jdir, "a1.jsonl"), []byte(`{"t":"2026-12-20T10:00:00Z","l":"info","m":"Connexion 1"}`+"\n"+`{"t":"2026-12-20T10:00:01Z","l":"warn","c":1,"m":"Coupure"}`+"\n"), 0o644)
	os.WriteFile(filepath.Join(jdir, "zz.jsonl"), []byte(`{"t":"2026-12-20T10:00:00Z","l":"info","m":"orphelin"}`+"\n"), 0o644)
	os.WriteFile(state+".illisible-1700000000", []byte("x"), 0o644)
	if len(LegacyFiles(state, jdir)) != 5 {
		t.Fatalf("anciens fichiers : %v", LegacyFiles(state, jdir))
	}

	db := testDB(t, t.Name())
	db.Exec(`INSERT INTO downloads(id, pos, record) VALUES ('b2', 0, '{"url":"déjà là"}')`) // import précédent interrompu
	n, err := ImportLegacy(db, state, jdir)
	if err != nil || n != 1 {
		t.Fatalf("ImportLegacy = %d, %v", n, err)
	}
	recs, _ := readRecords(db)
	if len(recs) != 2 || recs[0].ID != "b2" || recs[0].URL != "déjà là" || recs[1].ID != "a1" || len(recs[1].Segments) != 1 || recs[1].Segments[0].Pos != 5 {
		t.Fatalf("relu : %+v", recs)
	}
	es := newJournal(db).read("a1", 10)
	if len(es) != 2 || es[1].M != "Coupure" || es[1].C != 1 {
		t.Errorf("journal importé : %+v", es)
	}
	if n := count(t, db, "SELECT count(*) FROM download_log WHERE download_id = 'zz'"); n != 0 {
		t.Error("journal d'un téléchargement absent de la liste importé")
	}
	if left := LegacyFiles(state, jdir); len(left) != 0 {
		t.Errorf("anciens fichiers restés : %v", left)
	}
	if _, err := os.Stat(jdir); !os.IsNotExist(err) {
		t.Error("dossier des journaux vide non supprimé")
	}
	// rien à importer
	if n, err := ImportLegacy(db, state, jdir); n != 0 || err != nil {
		t.Errorf("deuxième import : %d, %v", n, err)
	}
}
