package downloader

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Le User-Agent réglé part avec chaque requête ; sans lui, certains hébergeurs répondent 403.
func TestUserAgent(t *testing.T) {
	const want = "Mozilla/5.0 test"
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.UserAgent())
	}))
	defer srv.Close()
	ua := want
	c := &http.Client{Transport: uaTransport{base: http.DefaultTransport, ua: func() string { return ua }}}
	for range 2 {
		resp, err := c.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		ua = "Autre/2"
	}
	if len(got) != 2 || got[0] != want || got[1] != "Autre/2" {
		t.Fatalf("User-Agent reçus %q, attendu [%q \"Autre/2\"] (changement à chaud)", got, want)
	}
}
