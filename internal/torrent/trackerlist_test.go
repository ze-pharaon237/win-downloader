package torrent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseTrackers(t *testing.T) {
	body := "udp://tracker.opentrackr.org:1337/announce\n\n" +
		"UDP://tracker.opentrackr.org:1337/announce\r\n" + // doublon (casse)
		"http://tracker.example.org:80/announce, https://t.example.net/announce;\n" +
		`<a href="wss://tracker.webtorrent.dev">wss</a> (udp://open.demonii.com:1337/announce).` + "\n" +
		"ftp://pas-un-tracker.org/ udp:// udp:///sans-hote\n"
	want := []string{
		"udp://tracker.opentrackr.org:1337/announce",
		"http://tracker.example.org:80/announce",
		"https://t.example.net/announce",
		"wss://tracker.webtorrent.dev",
		"udp://open.demonii.com:1337/announce",
	}
	if got := parseTrackers(body); !slices.Equal(got, want) {
		t.Fatalf("parseTrackers :\n got %q\nwant %q", got, want)
	}
}

func TestTrackerListRefresh(t *testing.T) {
	page := "udp://a.example:1337/announce\nudp://b.example:6969/announce\n"
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/deux" {
			w.Write([]byte("udp://B.example:6969/announce\nhttps://c.example/announce\n")) // b en double
			return
		}
		w.WriteHeader(status)
		w.Write([]byte(page))
	}))
	defer srv.Close()

	one, two := srv.URL+"/un", srv.URL+"/deux"
	addrs := []string{one}
	path := filepath.Join(t.TempDir(), "torrents", "trackerlist.json")
	l := newTrackerLister(path, func() []string { return addrs })
	var events atomic.Int32
	l.emit = func(TrackerLists) { events.Add(1) }
	ctx := context.Background()
	now := time.Now()

	if !l.due(one, now) || l.due("", now) {
		t.Fatal("due : une adresse jamais lue est à lire, aucune adresse ne l'est jamais")
	}
	if got := l.get(); len(got.Lists) != 1 || got.Lists[0].URL != one || got.Lists[0].FetchedAt != "" {
		t.Fatalf("get avant lecture : %+v", got)
	}
	st, err := l.refresh(ctx, one)
	if err != nil || len(st.Trackers) != 2 || st.Busy || st.FetchedAt == "" {
		t.Fatalf("refresh : %+v, %v", st, err)
	}
	if n := events.Load(); n != 2 { // début (busy) et fin
		t.Fatalf("événements : %d", n)
	}
	if l.due(one, now) || !l.due(one, now.Add(25*time.Hour)) {
		t.Fatal("due : relue au bout d'un jour seulement")
	}

	// deux listes : trackers réunis sans doublon
	addrs = []string{one, two}
	all, err := l.refreshAll(ctx)
	if err != nil || len(all.Lists) != 2 || all.Total != 3 {
		t.Fatalf("refreshAll : %+v, %v", all, err)
	}
	want := []string{"udp://a.example:1337/announce", "udp://b.example:6969/announce", "https://c.example/announce"}
	if got := l.trackers(); !slices.Equal(got, want) {
		t.Fatalf("trackers : %q", got)
	}

	// échec : la liste précédente est gardée, nouvel essai une heure après
	status = http.StatusNotFound
	st, err = l.refresh(ctx, one)
	if err == nil || len(st.Trackers) != 2 || st.Error == "" {
		t.Fatalf("échec : %+v, %v", st, err)
	}
	if l.due(one, time.Now().Add(30*time.Minute)) {
		t.Fatal("due : pas de nouvel essai avant une heure")
	}
	if _, err := l.refreshAll(ctx); err == nil {
		t.Fatal("refreshAll : l'échec d'une liste doit être signalé")
	}

	// copie locale relue au démarrage
	l2 := newTrackerLister(path, func() []string { return addrs })
	if got := l2.get(); len(got.Lists) != 2 || len(got.Lists[0].Trackers) != 2 || got.Lists[0].Error == "" || got.Total != 3 {
		t.Fatalf("copie locale : %+v", got)
	}

	// adresse retirée des réglages : ses trackers ne comptent plus, puis elle est oubliée
	addrs = []string{two}
	if got := l.trackers(); len(got) != 2 {
		t.Fatalf("adresse retirée : %q", got)
	}
	l.prune()
	if l2 := newTrackerLister(path, func() []string { return []string{one, two} }); l2.get().Lists[0].FetchedAt != "" {
		t.Fatal("prune : la liste retirée doit être oubliée, copie locale comprise")
	}

	// page sans tracker : erreur
	status, page = http.StatusOK, "<html>rien ici</html>"
	if _, err := l.refresh(ctx, one); err == nil {
		t.Fatal("page sans tracker acceptée")
	}
}

// Ancien format de la copie locale (une seule liste) : relu.
func TestTrackerListOldFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trackerlist.json")
	os.WriteFile(path, []byte(`{"url":"https://x.example/l.txt","trackers":["udp://a.example:1/announce"],"fetchedAt":"2026-12-21T10:00:00Z","busy":true}`), 0o644)
	l := newTrackerLister(path, func() []string { return []string{"https://x.example/l.txt"} })
	if got := l.get(); len(got.Lists) != 1 || len(got.Lists[0].Trackers) != 1 || got.Lists[0].Busy {
		t.Fatalf("ancien format : %+v", got)
	}
}
