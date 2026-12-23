package store

import (
	"path/filepath"
	"testing"
)

func TestDSN(t *testing.T) {
	for _, c := range []struct {
		path    string
		network bool
		want    string
	}{
		{`C:\Outils\NgBlays\data.db`, false, "file:///C:/Outils/NgBlays/data.db?"},
		{`\\wsl.localhost\Ubuntu\home\ng\data.db`, true, "file:////wsl.localhost/Ubuntu/home/ng/data.db?"},
		{"/tmp/a ?#%/data.db", false, "file:///tmp/a %3f%23%25/data.db?"},
	} {
		got := dsn(filepath.FromSlash(c.path), c.network)
		if len(got) < len(c.want) || got[:len(c.want)] != c.want {
			t.Errorf("dsn(%q) = %q, début attendu %q", c.path, got, c.want)
		}
	}
	if d := dsn("/x/data.db", true); !contains(d, "nolock=1") || !contains(d, "journal_mode(DELETE)") {
		t.Errorf("partage réseau : %q", d)
	}
	if d := dsn("/x/data.db", false); contains(d, "nolock") || !contains(d, "journal_mode(WAL)") {
		t.Errorf("disque local : %q", d)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestOpenSchema(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	db, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if db.Network() || db.Warning() != "" {
		t.Error("disque local vu comme un partage réseau")
	}
	var mode string
	db.QueryRow("PRAGMA journal_mode").Scan(&mode)
	if mode != "wal" {
		t.Errorf("journal_mode = %q", mode)
	}
	if _, err := db.Exec(`INSERT INTO downloads(id, pos, record) VALUES ('a', 0, '{"url":"https://x/y","name":"y","state":"done"}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO segments(download_id, n, start, pos, "end", conn, done) VALUES ('a', 0, 0, 5, 10, 1, 0)`); err != nil {
		t.Fatal(err)
	}
	var url string
	if err := db.QueryRow("SELECT url FROM downloads WHERE id = 'a'").Scan(&url); err != nil || url != "https://x/y" {
		t.Errorf("colonne calculée url = %q (%v)", url, err)
	}
	// clés étrangères actives : les segments partent avec leur téléchargement
	db.Exec("DELETE FROM downloads WHERE id = 'a'")
	var n int
	db.QueryRow("SELECT count(*) FROM segments").Scan(&n)
	if n != 0 {
		t.Errorf("%d segment(s) restés après la suppression du téléchargement", n)
	}
	db.Close()

	// réouverture : schéma déjà à jour, rien n'est recréé
	db, err = Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	db.QueryRow("PRAGMA user_version").Scan(&v)
	if v != len(schema) {
		t.Errorf("user_version = %d, attendu %d", v, len(schema))
	}
}

func TestNewerSchemaRefused(t *testing.T) {
	p := filepath.Join(t.TempDir(), FileName)
	db, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec("PRAGMA user_version = 99")
	db.Close()
	if db, err := Open(p); err == nil {
		db.Close()
		t.Fatal("une base d'une version plus récente doit être refusée")
	}
}
