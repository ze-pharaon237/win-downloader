// Package core contient les contrats et la plomberie partagés par tous les modules.
// Il ne dépend d'aucun autre paquet du projet, ni de Wails (seulement de huma, pour décrire les routes HTTP).
package core

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// Emitter publie un événement vers l'interface (et vers les clients SSE de l'API)
// sans que le module sache comment il est transporté.
// Emit ne bloque jamais.
type Emitter interface {
	Emit(event string, data any)
}

// Module est une brique fonctionnelle de l'application (téléchargements, réglages…).
// main.go assemble la liste des modules ; ni desktop ni l'API ne les connaissent un par un.
type Module interface {
	// Name sert aux logs et aux messages d'erreur.
	Name() string
	// Start lance le module. ctx est annulé à la fermeture de l'application.
	Start(ctx context.Context, emit Emitter) error
	// Stop libère les ressources (connexions en cours, fichiers ouverts).
	Stop(ctx context.Context) error
	// Bindings renvoie les structs dont les méthodes exportées sont appelables depuis le JS
	// (window.go.<paquet>.<Struct>.<Méthode>). Ne jamais y mettre le Module lui-même :
	// Start/Stop deviendraient appelables depuis l'interface.
	Bindings() []any
	// Routes branche les routes HTTP du module. Celles déclarées sur h.API apparaissent
	// automatiquement dans la spec OpenAPI (/openapi.json) et dans Swagger UI (/docs).
	// Les routes sous /api/ sont protégées par le jeton ; celles sous /dev/ sont publiques.
	Routes(h HTTP)
	// Events décrit les événements que le module publie (nom → exemple de charge utile),
	// pour la documentation du flux SSE /api/events. nil si aucun.
	Events() map[string]any
}

// HTTP regroupe les deux façons de déclarer une route.
type HTTP struct {
	API huma.API       // routes documentées : entrées/sorties typées, spec OpenAPI générée
	Mux *http.ServeMux // routes brutes, hors documentation (ex. /dev/testfile, qui gère lui-même les Range)
}
