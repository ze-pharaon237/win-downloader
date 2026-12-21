package desktop

import (
	"slices"
	"testing"

	"ngblays-downloader/internal/core"
)

func TestPageGate(t *testing.T) {
	var g pageGate
	var got []string
	emit := func(e core.Event) { got = append(got, e.Name+"="+e.Data.(string)) }

	g.send(core.Event{Name: "a", Data: "1"}, emit)
	if !slices.Equal(got, []string{"a=1"}) {
		t.Fatalf("page éveillée : envoi direct attendu, reçu %v", got)
	}

	got = nil
	g.close()
	g.send(core.Event{Name: "snap", Data: "1"}, emit)
	g.send(core.Event{Name: "set", Data: "1"}, emit)
	g.send(core.Event{Name: "snap", Data: "2"}, emit)
	if len(got) != 0 {
		t.Fatalf("page endormie : rien ne doit partir, reçu %v", got)
	}

	g.open(emit)
	// dernier de chaque nom, dans l'ordre de leur dernière arrivée
	if want := []string{"set=1", "snap=2"}; !slices.Equal(got, want) {
		t.Fatalf("au réveil : %v attendu, reçu %v", want, got)
	}

	got = nil
	g.send(core.Event{Name: "snap", Data: "3"}, emit)
	if !slices.Equal(got, []string{"snap=3"}) {
		t.Fatalf("après le réveil : envoi direct attendu, reçu %v", got)
	}
}
