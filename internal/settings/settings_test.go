package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Réglages de la v2.1 retirés (fichiers devenus data.db, journal technique à chemin fixe) : rendus
// par Legacy pour l'import, puis effacés du fichier.
func TestLegacySettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte(`{"downloads":{"stateFile":"D:\\x\\downloads.json","maxActive":2},
		"journal":{"enabled":true,"level":"debug","dir":"D:\\x\\journaux"},"dev":{"logFile":"D:\\x\\app.log","logLevel":"debug"}}`), 0o600)
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if l := m.Legacy(); l.StateFile != `D:\x\downloads.json` || l.JournalDir != `D:\x\journaux` {
		t.Fatalf("Legacy : %+v", l)
	}
	if g := m.Get(); g.Downloads.MaxActive != 2 || g.Journal.Level != "debug" || g.Dev.LogLevel != "debug" || g.Dev.Enabled {
		t.Fatalf("réglages relus : %+v %+v %+v", g.Downloads, g.Journal, g.Dev)
	}
	b, _ := os.ReadFile(path)
	for _, k := range []string{"stateFile", "journaux", "logFile"} {
		if strings.Contains(string(b), k) {
			t.Errorf("%s encore dans settings.json", k)
		}
	}
	// un fichier à jour n'a rien d'ancien à importer
	if m, _ := Open(path); m.Legacy() != (Legacy{}) {
		t.Errorf("Legacy après réécriture : %+v", m.Legacy())
	}
	// dev.enabled se change dans le fichier
	os.WriteFile(path, []byte(`{"dev":{"enabled":true}}`), 0o600)
	if m, _ := Open(path); !m.Get().Dev.Enabled {
		t.Error("dev.enabled non relu")
	}
}

// trackersURL (une seule liste, ancienne version) devient trackerLists.
func TestMigrateTrackersURL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte(`{"torrents":{"trackersURL":"https://example.org/t.txt"}}`), 0o600)
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Get().Torrents.TrackerLists; len(got) != 1 || got[0] != "https://example.org/t.txt" {
		t.Fatalf("migration : %q", got)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "trackersURL") {
		t.Fatal("l'ancien champ doit disparaître du fichier")
	}
}

func TestTorrentsSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s := m.Get()
	if p := s.Torrents.Net.Port; p < 10000 || p >= 49000 {
		t.Fatalf("port tiré hors plage : %d", p)
	}
	if s.Torrents.Tuning.Conns != 150 || s.Torrents.Tuning.PipeMiB != 512 || s.Torrents.Trackers == nil {
		t.Fatalf("valeurs initiales : %+v", s.Torrents)
	}
	// le port tiré est enregistré : il ne change pas au lancement suivant
	m2, err := Open(path)
	if err != nil || m2.Get().Torrents.Net.Port != s.Torrents.Net.Port {
		t.Fatalf("port non conservé : %v", err)
	}

	ok := s
	ok.Torrents.Trackers = []string{"udp://tracker.opentrackr.org:1337/announce", "wss://tracker.webtorrent.dev"}
	ok.Torrents.TrackerLists = []string{"https://example.org/trackers_best.txt", "https://example.net/all.txt"}
	if _, err := m.Update(ok); err != nil {
		t.Fatalf("réglages valides refusés : %v", err)
	}
	for name, f := range map[string]func(*Torrents){
		"tracker ftp":       func(r *Torrents) { r.Trackers = []string{"ftp://x.org/announce"} },
		"tracker sans hôte": func(r *Torrents) { r.Trackers = []string{"udp://"} },
		"tracker espace":    func(r *Torrents) { r.Trackers = []string{"udp://a.org:1/ x"} },
		"url liste":         func(r *Torrents) { r.TrackerLists = []string{"udp://a.org/list"} },
		"liste en double":   func(r *Torrents) { r.TrackerLists = []string{"https://a.org/l", "https://a.org/l"} },
		"dossier relatif":   func(r *Torrents) { r.Dir = "Torrents" },
		"seed":              func(r *Torrents) { r.SeedUntil = "parfois" },
		"ratio":             func(r *Torrents) { r.SeedRatio = 0 },
		"port":              func(r *Torrents) { r.Net.Port = 80 },
		"chiffrement":       func(r *Torrents) { r.Net.Encryption = "oui" },
		"pièces en cours":   func(r *Torrents) { r.Tuning.PipeMiB = 100 },
		"connexions":        func(r *Torrents) { r.Tuning.Conns = 5 },
	} {
		bad := m.Get()
		f(&bad.Torrents)
		if _, err := m.Update(bad); err == nil {
			t.Errorf("%s : valeur invalide acceptée", name)
		}
	}
}

func TestLayouts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	// ancien fichier, sans dispositions : une table vide, jamais null
	if err := os.WriteFile(path, []byte(`{"ui":{"lang":"fr"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if l := m.Get().UI.Layouts; l == nil || len(l) != 0 {
		t.Fatalf("dispositions d'un ancien fichier : %v", l)
	}

	good := Layout{V: 2, Center: LayoutZone{Panes: []string{"list", "general"}, Active: "general"},
		LeftB: LayoutZone{Panes: []string{"pieces"}}, Bottom: LayoutZone{Panes: []string{"peers", "files"}},
		LeftW: 0.2, RightW: 0.25, BottomH: 0.4, LeftH: 0.5, LeftFull: true}
	s := m.Get()
	s.UI.Layouts["torrents"] = good
	if _, err := m.Update(s); err != nil {
		t.Fatalf("disposition valide refusée : %v", err)
	}
	// la copie rendue par Get ne partage rien avec l'état du module
	g := m.Get()
	g.UI.Layouts["torrents"].Center.Panes[0] = "x"
	if m.Get().UI.Layouts["torrents"].Center.Panes[0] != "list" {
		t.Fatal("Get partage les listes de panneaux")
	}

	for name, f := range map[string]func(*Layout){
		"en double":         func(l *Layout) { l.Right.Panes = []string{"peers"} },
		"en double (bas)":   func(l *Layout) { l.RightB.Panes = []string{"pieces"} },
		"affiché absent":    func(l *Layout) { l.Bottom.Active = "list" },
		"identifiant":       func(l *Layout) { l.Left.Panes = []string{"Liste !"} },
		"largeur":           func(l *Layout) { l.LeftW = 0.95 },
		"largeurs ensemble": func(l *Layout) { l.LeftW, l.RightW = 0.5, 0.5 },
		"hauteur":           func(l *Layout) { l.BottomH = 0.05 },
		"partage":           func(l *Layout) { l.RightH = 0.95 },
		"version":           func(l *Layout) { l.V = 3 },
	} {
		bad := m.Get()
		l := bad.UI.Layouts["torrents"]
		f(&l)
		bad.UI.Layouts["torrents"] = l
		if _, err := m.Update(bad); err == nil {
			t.Errorf("%s : disposition invalide acceptée", name)
		}
	}
	bad := m.Get()
	bad.UI.Layouts["Torrents!"] = good
	if _, err := m.Update(bad); err == nil {
		t.Error("identifiant d'onglet invalide accepté")
	}
}

func TestTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"ui":{"lang":"fr"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if tb := m.Get().UI.Tables; tb == nil || len(tb) != 0 {
		t.Fatalf("tableaux d'un ancien fichier : %v", tb)
	}
	s := m.Get()
	s.UI.Tables["torrents-list"] = Table{Cols: map[string]bool{"hash": true, "ratio": false}, Order: []string{"size", "name", "avgDown", "lastActive"}, Widths: map[string]int{"name": 320, "avgDown": 90}}
	if _, err := m.Update(s); err != nil {
		t.Fatalf("colonnes valides refusées : %v", err)
	}
	g := m.Get()
	g.UI.Tables["torrents-list"].Widths["name"] = 1
	g.UI.Tables["torrents-list"].Order[0] = "x"
	if m.Get().UI.Tables["torrents-list"].Order[0] != "size" {
		t.Fatal("Get partage l'ordre des colonnes")
	}
	if m.Get().UI.Tables["torrents-list"].Widths["name"] != 320 {
		t.Fatal("Get partage les largeurs")
	}
	for name, tb := range map[string]Table{
		"largeur":     {Widths: map[string]int{"name": 5}},
		"colonne":     {Cols: map[string]bool{"Nom !": true}},
		"ordre":       {Order: []string{"name", "size", "name"}},
		"identifiant": {},
	} {
		bad := m.Get()
		id := "torrents-list"
		if name == "identifiant" {
			id = "Tableau !"
		}
		bad.UI.Tables[id] = tb
		if _, err := m.Update(bad); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
}
