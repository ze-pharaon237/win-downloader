package update

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type events struct{ got []View }

func (e *events) Emit(name string, data any) {
	if name == EventChanged {
		e.got = append(e.got, data.(View))
	}
}

func TestCheck(t *testing.T) {
	tag := "v1.2.0.0"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://github.com/%s/releases/tag/%s","assets":[]}`, tag, Repo, tag)
	}))
	defer srv.Close()
	old := APIBase
	APIBase = srv.URL
	defer func() { APIBase = old }()

	m := New("1.1.0.3", t.TempDir(), func() Config { return Config{} })
	ev := &events{}
	m.emit = ev
	if !m.check(true) {
		t.Fatal("check : GitHub n'a pas répondu")
	}
	v := m.View()
	if v.Latest != "1.2.0.0" || v.Checking || v.Error != "" || v.CheckedAt == 0 || v.URL != "https://github.com/"+Repo+"/releases/tag/"+tag {
		t.Errorf("View après vérification = %+v", v)
	}
	if len(ev.got) != 2 || !ev.got[0].Checking || ev.got[1].Latest != "1.2.0.0" {
		t.Errorf("événements = %+v", ev.got)
	}
	if ver, ready := m.State(); ver != "1.2.0.0" || ready {
		t.Errorf("State = %q, %v", ver, ready)
	}

	// la release publiée n'est plus plus récente (installée entre-temps) : plus rien à proposer
	tag = "v1.1.0.3"
	m.check(false)
	if v := m.View(); v.Latest != "" || v.URL != "https://github.com/"+Repo+"/releases/latest" {
		t.Errorf("View sans nouvelle version = %+v", v)
	}
	if err := m.Install(); err == nil {
		t.Error("Install sans nouvelle version connue : erreur attendue")
	}
}

func TestClean(t *testing.T) {
	dir := t.TempDir()
	up := filepath.Join(dir, dirName)
	os.MkdirAll(up, 0o755)
	for _, n := range []string{
		"ngblays-downloader-setup-1.0.0.0.exe",    // déjà installée
		"ngblays-downloader-portable-1.1.0.3.exe", // celle-ci
		"ngblays-downloader-setup-1.2.0.0.exe",    // plus récente : reste
		"ngblays-downloader-setup-1.3.0.0.exe.part",
		"autre.txt",
	} {
		os.WriteFile(filepath.Join(up, n), nil, 0o644)
	}
	m := New("1.1.0.3", dir, func() Config { return Config{} })
	m.clean("")
	left := func() []string {
		var out []string
		es, _ := os.ReadDir(up)
		for _, e := range es {
			out = append(out, e.Name())
		}
		return out
	}
	if got := left(); !slices.Equal(got, []string{"ngblays-downloader-setup-1.2.0.0.exe"}) {
		t.Errorf("après clean(\"\") : %v", got)
	}
	keep := filepath.Join(up, "ngblays-downloader-setup-1.4.0.0.exe")
	os.WriteFile(keep, nil, 0o644)
	m.clean(keep)
	if got := left(); !slices.Equal(got, []string{"ngblays-downloader-setup-1.4.0.0.exe"}) {
		t.Errorf("après clean(keep) : %v", got)
	}
	os.Remove(keep)
	m.clean("")
	if _, err := os.Stat(up); !os.IsNotExist(err) {
		t.Error("dossier updates vide : il devrait être retiré")
	}
}

func TestInterval(t *testing.T) {
	for when, want := range map[string]time.Duration{"startup": 0, "1h": time.Hour, "6h": 6 * time.Hour, "daily": 24 * time.Hour, "": 0} {
		if got := Interval(when); got != want {
			t.Errorf("Interval(%q) = %v, attendu %v", when, got, want)
		}
	}
}
