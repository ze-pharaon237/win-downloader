package update

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		latest, current string
		want            bool
	}{
		{"1.2.0.0", "1.1.0.3", true},
		{"v1.1.0.4", "1.1.0.3", true},
		{"1.1.0.3", "1.1.0.3", false},
		{"1.0.9.9", "1.1.0.0", false},
		{"1.10.0.0", "1.9.0.0", true}, // comparaison des nombres, pas du texte
		{"2.0.0", "1.0.0.0", false},   // illisible
		{"1.0.0.0", "dev", false},
		{"1.0.0.70000", "1.0.0.0", false},
	} {
		if got := Newer(c.latest, c.current); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.latest, c.current, got)
		}
	}
}

func TestParseSums(t *testing.T) {
	a := strings.Repeat("ab", 32)
	b := strings.Repeat("CD", 32)
	got := ParseSums([]byte(a + "  setup.exe\r\n" + b + " *portable.exe\nbad line\n" + strings.Repeat("z", 64) + "  x.exe\n"))
	if len(got) != 2 || got["setup.exe"] != a || got["portable.exe"] != strings.ToLower(b) {
		t.Errorf("ParseSums = %v", got)
	}
}

// fakeGitHub : une release v1.2.0.0 avec le setup, l'exe portable et SHA256SUMS.txt.
func fakeGitHub(t *testing.T, setup []byte, sumOf func(name string, data []byte) string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	setupName := "ngblays-downloader-setup-1.2.0.0.exe"
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/me/app/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			http.Error(w, "UA", http.StatusForbidden)
			return
		}
		fmt.Fprintf(w, `{"tag_name":"v1.2.0.0","html_url":"https://github.com/me/app/releases/tag/v1.2.0.0","assets":[
			{"name":%q,"browser_download_url":"%s/dl/setup","size":%d},
			{"name":"ngblays-downloader-portable-1.2.0.0.exe","browser_download_url":"%s/dl/portable"},
			{"name":"SHA256SUMS.txt","browser_download_url":"%s/dl/sums"},
			{"name":"autre.zip","browser_download_url":"%s/dl/x"}]}`, setupName, srv.URL, len(setup), srv.URL, srv.URL, srv.URL)
	})
	mux.HandleFunc("/dl/setup", func(w http.ResponseWriter, r *http.Request) { downloads.Add(1); w.Write(setup) })
	mux.HandleFunc("/dl/sums", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", sumOf(setupName, setup), setupName)
	})
	srv = httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	old := APIBase
	APIBase = srv.URL
	t.Cleanup(func() { APIBase = old })
	return srv
}

// downloads compte les téléchargements du setup.
var downloads atomic.Int64

func TestFileVersion(t *testing.T) {
	for name, want := range map[string]string{
		"ngblays-downloader-setup-1.2.0.0.exe":      "1.2.0.0",
		"ngblays-downloader-portable-1.2.0.5.exe":   "1.2.0.5",
		"ngblays-downloader-setup-1.2.0.0.exe.part": "",
		"ngblays-downloader-setup-latest.exe":       "",
		"autre.exe":                                 "",
	} {
		if got, ok := FileVersion(name); got != want || ok != (want != "") {
			t.Errorf("FileVersion(%q) = %q, %v", name, got, ok)
		}
	}
}

func sha(_ string, data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func TestLatestAndDownload(t *testing.T) {
	setup := []byte("MZ… faux setup")
	srv := fakeGitHub(t, setup, sha)
	r, err := Latest(srv.Client(), "me/app", "test")
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != "1.2.0.0" || r.URL != "https://github.com/me/app/releases/tag/v1.2.0.0" ||
		r.Setup.Name != "ngblays-downloader-setup-1.2.0.0.exe" || r.Portable.Name == "" || r.Sums.Name != "SHA256SUMS.txt" {
		t.Fatalf("release = %+v", r)
	}
	dir := filepath.Join(t.TempDir(), "updates")
	path, err := Download(srv.Client(), r.Setup, r.Sums, dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != string(setup) {
		t.Errorf("fichier téléchargé : %q", data)
	}
	// Déjà téléchargé (démarrage suivant) : pas de nouveau téléchargement.
	before := downloads.Load()
	if p, err := Download(srv.Client(), r.Setup, r.Sums, dir, "test"); err != nil || p != path || downloads.Load() != before {
		t.Errorf("fichier déjà là : %q, %v, %d téléchargements de plus", p, err, downloads.Load()-before)
	}
	// Abîmé : téléchargé de nouveau.
	os.WriteFile(path, []byte("abîmé"), 0o644)
	if _, err := Download(srv.Client(), r.Setup, r.Sums, dir, "test"); err != nil || downloads.Load() != before+1 {
		t.Errorf("fichier abîmé : %v, %d téléchargements de plus", err, downloads.Load()-before)
	}
	// Absent de SHA256SUMS.txt : refusé.
	if _, err := Download(srv.Client(), r.Portable, r.Sums, dir, "test"); err == nil {
		t.Error("exe portable sans empreinte : erreur attendue")
	}
}

func TestDownloadBadSum(t *testing.T) {
	srv := fakeGitHub(t, []byte("setup modifié"), func(string, []byte) string { return strings.Repeat("0", 64) })
	r, err := Latest(srv.Client(), "me/app", "test")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := Download(srv.Client(), r.Setup, r.Sums, dir, "test"); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("err = %v ; attendu : empreinte différente", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("rien ne doit rester après une erreur : %v", entries)
	}
}

func TestFromAPI(t *testing.T) {
	if _, err := fromAPI(apiRelease{TagName: "v1.0.0.0", Prerelease: true}, "me/app"); err == nil {
		t.Error("préversion : erreur attendue")
	}
	if _, err := fromAPI(apiRelease{TagName: "latest"}, "me/app"); err == nil {
		t.Error("tag sans version : erreur attendue")
	}
	// Adresse de page hors du dépôt : remplacée.
	r, err := fromAPI(apiRelease{TagName: "v1.0.0.0", HTMLURL: "https://exemple.com/piege"}, "me/app")
	if err != nil || r.URL != "https://github.com/me/app/releases/tag/v1.0.0.0" {
		t.Errorf("r=%+v err=%v", r, err)
	}
}

func TestLatestErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()
	old := APIBase
	APIBase = srv.URL
	defer func() { APIBase = old }()
	if _, err := Latest(srv.Client(), "me/app", "test"); err == nil || !strings.Contains(err.Error(), "aucune version") {
		t.Errorf("err = %v", err)
	}
}
