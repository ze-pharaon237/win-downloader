// Package api expose l'application sur un port HTTP : santé, flux d'événements (SSE),
// et les routes que chaque module déclare lui-même. L'API ne connaît aucun module en particulier.
//
// La spec OpenAPI 3.1 est générée au démarrage par huma à partir des types Go des routes
// (rien à maintenir à la main) ; Swagger UI, embarqué dans l'exe, la présente sur /docs.
//
// Tout se reconfigure à chaud (Apply) : activer/couper, changer de port, de jeton, publier ou non /docs.
package api

import (
	"context"
	"crypto/subtle"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/danielgtaylor/huma/v2/sse"

	"ngblays-downloader/internal/core"
)

const EventStatus = "api:status"

//go:embed swaggerui
var swaggerUI embed.FS

// Config : la partie des réglages qui concerne l'API.
type Config struct {
	Enabled bool
	Addr    string
	Token   string
	Docs    bool
}

// Status : état réel du serveur, affiché dans les Réglages.
type Status struct {
	Running bool   `json:"running"`
	Addr    string `json:"addr"`
	Docs    bool   `json:"docs"`
	Error   string `json:"error,omitempty"`
}

type Server struct {
	bus    *core.Bus
	mux    *http.ServeMux
	api    huma.API
	events map[string]any

	token atomic.Value // string
	docs  atomic.Bool

	mu     sync.Mutex
	srv    *http.Server
	addr   string
	status Status
}

func New(bus *core.Bus, version string) *Server {
	s := &Server{bus: bus, mux: http.NewServeMux(), events: map[string]any{EventStatus: Status{}}}
	s.token.Store("")

	cfg := huma.DefaultConfig("NgBlays - Downloader API", version)
	cfg.Info.Description = "API locale de NgBlays - Downloader. Toutes les routes /api/* (sauf /api/health) exigent le jeton " +
		"visible dans Réglages → API : en-tête `Authorization: Bearer <jeton>`, ou `?token=<jeton>` pour /api/events."
	cfg.DocsPath = ""     // on sert notre propre Swagger UI (embarqué, fonctionne hors ligne)
	cfg.CreateHooks = nil // pas de champ « $schema » ni d'en-tête Link dans les réponses
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"jeton": {Type: "http", Scheme: "bearer", Description: "Jeton de Réglages → API"},
	}
	cfg.Security = []map[string][]string{{"jeton": {}}}
	s.api = humago.New(s.mux, cfg)

	type healthOut struct {
		Body struct {
			Status string `json:"status" example:"ok"`
		}
	}
	huma.Register(s.api, huma.Operation{OperationID: "health", Method: http.MethodGet, Path: "/api/health",
		Summary: "Santé", Description: "Seule route sans jeton.", Tags: []string{"Système"}, Security: []map[string][]string{}},
		func(context.Context, *struct{}) (*healthOut, error) {
			o := &healthOut{}
			o.Body.Status = "ok"
			return o, nil
		})

	s.mux.HandleFunc("GET /docs", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(docsPage))
	})
	s.mux.Handle("GET /docs/", http.StripPrefix("/docs/", http.FileServerFS(mustSub(swaggerUI, "swaggerui"))))
	return s
}

// Mount branche les routes de chaque module et documente leurs événements, puis déclare /api/events.
// À appeler une seule fois, avec tous les modules.
func (s *Server) Mount(mods ...core.Module) {
	h := core.HTTP{API: s.api, Mux: s.mux}
	for _, m := range mods {
		m.Routes(h)
		for k, v := range m.Events() {
			s.events[k] = v
		}
	}
	type eventsIn struct {
		Token string `query:"token" doc:"Jeton (EventSource ne sait pas envoyer d'en-tête)"`
		Light bool   `query:"light" doc:"Version allégée des événements qui en ont une (downloader:snapshot sans conns ni segments)"`
	}
	sse.Register(s.api, huma.Operation{OperationID: "events", Method: http.MethodGet, Path: "/api/events",
		Summary: "Flux d'événements (SSE)", Tags: []string{"Système"},
		Description: "Tous les événements de l'appli en Server-Sent Events. Un client trop lent perd des événements, il ne freine jamais les téléchargements."},
		s.events, func(ctx context.Context, in *eventsIn, send sse.Sender) {
			ch, unsub := s.bus.SubscribeChan(32)
			defer unsub()
			ping := time.NewTicker(15 * time.Second)
			defer ping.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ping.C:
					if send.Comment("ping") != nil {
						return
					}
				case ev := <-ch:
					data := ev.Data
					if l, ok := data.(core.Lightener); ok && in.Light {
						data = l.Light()
					}
					if send.Data(data) != nil {
						return
					}
				}
			}
		})
}

// Handler renvoie le routeur complet, protégé par le jeton (utile aussi pour les tests).
func (s *Server) Handler() http.Handler { return s.guard(s.mux) }

// Apply applique la configuration. Le jeton et /docs changent instantanément ;
// un changement d'adresse ouvre d'abord le nouveau port (erreur → rien ne change), puis ferme l'ancien.
func (s *Server) Apply(c Config) error {
	s.token.Store(c.Token)
	s.docs.Store(c.Docs)
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.publishLocked() // les defer s'exécutent à l'envers : ceci passe avant Unlock
	s.status.Docs = c.Docs
	if !c.Enabled {
		s.stopLocked()
		s.status = Status{Docs: c.Docs}
		return nil
	}
	if s.srv != nil && s.addr == c.Addr {
		return nil
	}
	ln, err := net.Listen("tcp", c.Addr)
	if err != nil {
		err = fmt.Errorf("impossible d'écouter sur %s : %w", c.Addr, err)
		if s.srv == nil {
			s.status = Status{Addr: c.Addr, Docs: c.Docs, Error: err.Error()}
		}
		return err
	}
	s.stopLocked()
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	s.srv, s.addr = srv, c.Addr
	s.status = Status{Running: true, Addr: c.Addr, Docs: c.Docs}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.mu.Lock()
			s.status.Running, s.status.Error = false, err.Error()
			s.publishLocked()
			s.mu.Unlock()
		}
	}()
	return nil
}

func (s *Server) stopLocked() {
	if s.srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	s.srv.Shutdown(ctx) // les flux SSE ouverts sont coupés : les clients se reconnectent sur la nouvelle adresse
	s.srv, s.addr = nil, ""
}

func (s *Server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

func (s *Server) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// publishLocked diffuse l'état courant (sous s.mu).
func (s *Server) publishLocked() {
	st := s.status
	go s.bus.Emit(EventStatus, st)
}

// guard : jeton obligatoire sur /api/* (sauf /api/health), via « Authorization: Bearer … »
// ou ?token=… ; /docs et /openapi* n'existent que si la doc est activée ; /dev/* reste public.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == "/docs" || strings.HasPrefix(p, "/docs/") || strings.HasPrefix(p, "/openapi") || strings.HasPrefix(p, "/schemas/"):
			if !s.docs.Load() {
				http.NotFound(w, r)
				return
			}
		case strings.HasPrefix(p, "/api/") && p != "/api/health":
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if got == "" {
				got = r.URL.Query().Get("token")
			}
			want := s.token.Load().(string)
			if want == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"title":"Unauthorized","status":401,"detail":"jeton manquant ou invalide"}`))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func mustSub(f embed.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

const docsPage = `<!DOCTYPE html>
<html lang="fr"><head><meta charset="utf-8"><title>NgBlays - Downloader API</title>
<link rel="stylesheet" href="/docs/swagger-ui.css">
<style>body{margin:0;background:#fafafa}.topbar{display:none}</style></head>
<body><div id="ui"></div>
<script src="/docs/swagger-ui-bundle.js"></script>
<script>SwaggerUIBundle({url:"/openapi.json",dom_id:"#ui",persistAuthorization:true,tryItOutEnabled:true,deepLinking:true});</script>
</body></html>`
