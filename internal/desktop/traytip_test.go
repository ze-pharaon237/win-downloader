package desktop

import "testing"

func TestTrayTip(t *testing.T) {
	fr := TrayTipTexts{Idle: "Aucun téléchargement en cours", One: "1 téléchargement", Many: "{n} téléchargements",
		Pct: "{v} %", Rate: "Mo/s", Decimal: ",", Update: "Nouvelle version {v} disponible"}
	for _, c := range []struct {
		a    Activity
		want string
	}{
		{Activity{}, "App\nAucun téléchargement en cours"},
		{Activity{Count: 1, Received: 45, Size: 100, Speed: 31.24e6}, "App\n1 téléchargement · 45 % · 31,2 Mo/s"},
		{Activity{Count: 3, Speed: 0}, "App\n3 téléchargements · 0,0 Mo/s"},
	} {
		if got := trayTip("App", fr, c.a, ""); got != c.want {
			t.Errorf("trayTip(%+v) = %q, attendu %q", c.a, got, c.want)
		}
	}
	if got, want := trayTip("App", fr, Activity{}, "2.1.0.3"), "App\nAucun téléchargement en cours\nNouvelle version 2.1.0.3 disponible"; got != want {
		t.Errorf("trayTip avec mise à jour = %q, attendu %q", got, want)
	}
}
