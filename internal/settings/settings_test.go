package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestForcedValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	m, err := Open(path, map[string]string{"API.Addr": "127.0.0.1:9999", "downloads.maxActive": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if g := m.Get(); g.API.Addr != "127.0.0.1:9999" || g.Downloads.MaxActive != 1 {
		t.Fatalf("valeurs forcées non appliquées : %s, %d", g.API.Addr, g.Downloads.MaxActive)
	}
	if f := m.Forced(); len(f) != 2 {
		t.Fatalf("forcés : %v", f)
	}
	onDisk := func() Settings {
		var s Settings
		b, _ := os.ReadFile(path)
		json.Unmarshal(b, &s)
		return s
	}
	if d := onDisk(); d.API.Addr != "127.0.0.1:8787" {
		t.Fatalf("le fichier ne doit pas recevoir la valeur forcée : %s", d.API.Addr)
	}

	// changer un autre réglage : les valeurs forcées restent appliquées, le fichier garde les siennes
	s := m.Get()
	s.Downloads.Parts = 32
	if _, err := m.Update(s); err != nil {
		t.Fatal(err)
	}
	if d := onDisk(); d.API.Addr != "127.0.0.1:8787" || d.Downloads.MaxActive != 3 || d.Downloads.Parts != 32 {
		t.Fatalf("fichier après mise à jour : %+v", d.Downloads)
	}
	if g := m.Get(); g.API.Addr != "127.0.0.1:9999" {
		t.Fatal("la valeur forcée doit rester appliquée")
	}

	// modifier le réglage forcé : la nouvelle valeur l'emporte et est enregistrée
	s = m.Get()
	s.API.Addr = "127.0.0.1:7000"
	if _, err := m.Update(s); err != nil {
		t.Fatal(err)
	}
	if d := onDisk(); d.API.Addr != "127.0.0.1:7000" {
		t.Fatalf("nouvelle valeur non enregistrée : %s", d.API.Addr)
	}
	if f := m.Forced(); len(f) != 1 || f[0] != "downloads.maxActive" {
		t.Fatalf("forcés restants : %v", f)
	}

	if _, err := Open(path, map[string]string{"api.inconnu": "x"}); err == nil {
		t.Error("chemin inconnu accepté")
	}
	if _, err := Open(path, map[string]string{"api.enabled": "peut-être"}); err == nil {
		t.Error("booléen invalide accepté")
	}
}
