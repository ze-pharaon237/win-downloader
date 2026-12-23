package legacy

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ngblays-downloader/internal/store"
)

func TestConfigINI(t *testing.T) {
	dir := t.TempDir()
	if _, found, _ := ConfigINI(dir); found {
		t.Fatal("config.ini absent vu comme présent")
	}
	os.WriteFile(filepath.Join(dir, "config.ini"), []byte("\xef\xbb\xbf; commentaire\r\n[interface]\r\nonglet_dev = true\r\n\r\n[forcer]\r\napi.addr = 127.0.0.1:8788\r\n"), 0o644)
	dev, found, forced := ConfigINI(dir)
	if !dev || !found || !slices.Equal(forced, []string{"api.addr = 127.0.0.1:8788"}) {
		t.Fatalf("ConfigINI = %v, %v, %q", dev, found, forced)
	}
	if err := RemoveConfigINI(dir); err != nil {
		t.Fatal(err)
	}
	if err := RemoveConfigINI(dir); err != nil {
		t.Fatalf("deuxième suppression : %v", err)
	}
}

// Les deux modules importent leurs anciens fichiers ; un ancien dossier vide suffit à déclencher l'import.
func TestRun(t *testing.T) {
	dir := t.TempDir()
	src := Sources{Dir: dir}
	if Pending(src) {
		t.Fatal("rien à importer dans un dossier vide")
	}
	os.WriteFile(filepath.Join(dir, "downloads.json"), []byte(`{"version":1,"downloads":[{"id":"a1","url":"https://x/a","state":"done"}]}`), 0o644)
	os.MkdirAll(filepath.Join(dir, "torrents", "meta"), 0o755)
	os.WriteFile(filepath.Join(dir, "torrents", "torrents.json"), []byte(`{"version":1,"torrents":[{"id":"`+
		"cccccccccccccccccccccccccccccccccccccccc"+`","name":"C","added":"2026-12-20T10:00:00Z"}]}`), 0o644)
	if !Pending(src) {
		t.Fatal("anciennes données non vues")
	}
	db, err := store.Open(filepath.Join(dir, store.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r, err := Run(db, src)
	if err != nil || r != (Result{Downloads: 1, Torrents: 1}) {
		t.Fatalf("Run = %+v, %v", r, err)
	}
	if Pending(src) {
		t.Fatal("anciennes données encore présentes après l'import")
	}
}
