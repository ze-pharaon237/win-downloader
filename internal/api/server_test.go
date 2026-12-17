package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"ngblays-downloader/internal/core"
)

type fakeModule struct{}

func (fakeModule) Name() string                              { return "fake" }
func (fakeModule) Start(context.Context, core.Emitter) error { return nil }
func (fakeModule) Stop(context.Context) error                { return nil }
func (fakeModule) Bindings() []any                           { return nil }
func (fakeModule) Events() map[string]any                    { return map[string]any{"fake:event": struct{ N int }{}} }
func (fakeModule) Routes(h core.HTTP) {
	type out struct{ Body struct{ OK bool } }
	huma.Get(h.API, "/api/fake", func(context.Context, *struct{}) (*out, error) { return &out{}, nil })
	h.Mux.HandleFunc("GET /dev/fake", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
}

func serve(h http.Handler, path, auth string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAuthAndDocs(t *testing.T) {
	s := New(core.NewBus(), "test")
	s.Mount(fakeModule{})
	if err := s.Apply(Config{Enabled: false, Token: "secret", Docs: true}); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	cases := []struct {
		path, auth string
		want       int
	}{
		{"/api/health", "", 200},
		{"/api/fake", "", 401},
		{"/api/fake", "Bearer faux", 401},
		{"/api/fake", "Bearer secret", 200},
		{"/api/fake?token=secret", "", 200},
		{"/dev/fake", "", 200},
		{"/docs", "", 200},
		{"/docs/swagger-ui.css", "", 200},
		{"/openapi.json", "", 200},
	}
	for _, c := range cases {
		if got := serve(h, c.path, c.auth).Code; got != c.want {
			t.Errorf("%s (%q) : %d, attendu %d", c.path, c.auth, got, c.want)
		}
	}

	// la spec générée contient les routes des modules et le flux SSE
	var spec struct{ Paths map[string]any }
	json.Unmarshal(serve(h, "/openapi.json", "").Body.Bytes(), &spec)
	for _, p := range []string{"/api/health", "/api/fake", "/api/events"} {
		if _, ok := spec.Paths[p]; !ok {
			t.Errorf("route %s absente de la spec OpenAPI", p)
		}
	}
	if !strings.Contains(serve(h, "/openapi.json", "").Body.String(), "fake:event") {
		t.Error("événement du module absent de la doc SSE")
	}

	// doc désactivée à chaud
	s.Apply(Config{Enabled: false, Token: "secret", Docs: false})
	for _, p := range []string{"/docs", "/openapi.json"} {
		if got := serve(h, p, "").Code; got != 404 {
			t.Errorf("%s avec la doc désactivée : %d, attendu 404", p, got)
		}
	}
}
