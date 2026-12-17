// Package settings porte toute la configuration de l'application, modifiable depuis l'interface :
// apparence, téléchargements, journal, notifications, API, outils de dev.
//
// Fichier : settings.json à côté de ngblays-downloader.exe, comme toutes les données de l'appli : supprimer
// le dossier de l'exe efface tout. Au premier lancement il est créé avec un état initial
// (dossier Téléchargements de l'utilisateur, jeton aléatoire…), ensuite tout se règle à l'écran.
//
// config.ini peut FORCER des valeurs au démarrage (section [forcer]) sans modifier le fichier :
// voir forced.go.
//
// Les autres modules ne lisent pas le fichier : main.go leur passe Get() et s'abonne aux
// changements avec BeforeChange (peut refuser, ex. port occupé) et AfterChange.
package settings

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"

	"ngblays-downloader/internal/core"
)

const EventChanged = "settings:changed"

type Settings struct {
	UI        UI        `json:"ui"`
	Downloads Downloads `json:"downloads"`
	System    System    `json:"system"`
	Journal   Journal   `json:"journal"`
	Notify    Notify    `json:"notify"`
	API       API       `json:"api"`
	Dev       Dev       `json:"dev"`
}

type UI struct {
	Lang         string      `json:"lang" doc:"Langue de l'interface : auto (celle de Windows) ou identifiant d'un fichier de frontend/src/i18n (fr, en…)"`
	Visualizer   string      `json:"visualizer" doc:"Identifiant du visualiseur (frontend/src/visualizers)"`
	Theme        string      `json:"theme" doc:"Identifiant du thème (frontend/src/themes), ou custom pour les couleurs de « custom »"`
	Custom       CustomTheme `json:"custom" doc:"Couleurs du thème personnalisé"`
	ReduceMotion bool        `json:"reduceMotion" doc:"Moins de particules, pas d'éclat final"`
	ConnPanel    bool        `json:"connPanel" doc:"Panneau des débits par connexion (colonne de droite)"`
	SidePanel    bool        `json:"sidePanel" doc:"Colonne de droite ouverte (bouton à côté des chiffres)"`
	Glass        Glass       `json:"glass" doc:"Transparence de la fenêtre, indépendante du thème"`
}

// Glass : effet de transparence de la fenêtre (matériaux Windows 11 + réglages de l'interface).
type Glass struct {
	Enabled bool   `json:"enabled" doc:"Fenêtre transparente"`
	Effect  string `json:"effect" enum:"acrylic,mica,tabbed,clear" doc:"acrylic : flou de ce qui est derrière ; mica : teinte du fond d'écran ; tabbed : Mica plus marqué ; clear : transparence nette, sans flou"`
	Opacity int    `json:"opacity" minimum:"10" maximum:"100" doc:"Opacité du fond de l'appli par-dessus l'effet (%)"`
	Grain   bool   `json:"grain" doc:"Léger grain, comme le verre dépoli"`
	Rim     bool   `json:"rim" doc:"Reflet sur le bord de la fenêtre"`
	Panels  bool   `json:"panels" doc:"Panneaux (liste, colonne de droite, détails) eux aussi translucides"`
}

type CustomTheme struct {
	Bg      string   `json:"bg" pattern:"^#[0-9a-fA-F]{6}$" doc:"Fond"`
	Accent  string   `json:"accent" pattern:"^#[0-9a-fA-F]{6}$" doc:"Accent (boutons, pourcentage)"`
	Ok      string   `json:"ok" pattern:"^#[0-9a-fA-F]{6}$" doc:"Succès (empreinte, terminé)"`
	Err     string   `json:"err" pattern:"^#[0-9a-fA-F]{6}$" doc:"Erreur, coupure"`
	Palette []string `json:"palette" minItems:"16" maxItems:"16" doc:"Une couleur par connexion (16, réutilisées au-delà)"`
}

type Downloads struct {
	Dir          string `json:"dir" doc:"Dossier de destination (chemin absolu)"`
	TempDir      string `json:"tempDir" doc:"Dossier des fichiers partiels .part ; vide = à côté du fichier final"`
	Connections  int    `json:"connections" minimum:"1" maximum:"32" doc:"Connexions simultanées par téléchargement (valeur par défaut)"`
	Parts        int    `json:"parts" minimum:"1" maximum:"256" doc:"Nombre de parties du fichier au départ (valeur par défaut)"`
	MaxActive    int    `json:"maxActive" minimum:"1" maximum:"16" doc:"Téléchargements simultanés ; les suivants attendent dans la file"`
	StateFile    string `json:"stateFile" doc:"Fichier JSON de la liste des téléchargements (reprise après fermeture)"`
	BufferKiB    int    `json:"bufferKiB" enum:"64,128,256,512,1024,2048,4096" doc:"Tampon de chaque connexion : données reçues regroupées avant écriture"`
	SyncMiB      int    `json:"syncMiB" enum:"64,128,256,512,1024,2048" doc:"Données écrites au plus avant de forcer leur écriture sur le disque"`
	SyncDelaySec int    `json:"syncDelaySec" minimum:"1" maximum:"60" doc:"Délai maximum avant de forcer l'écriture sur le disque"`
	CheckEvery   int    `json:"checkEverySec" enum:"0,30,60,300,600" doc:"Vérifie que les fichiers existent encore (secondes, 0 = jamais)"`
	LimitOn      bool   `json:"limitOn" doc:"Plafond de débit global activé (bouton à côté des chiffres)"`
	LimitMBps    int    `json:"limitMBps" minimum:"1" maximum:"10000" doc:"Plafond de débit global, toutes connexions confondues (Mo/s). Gardé quand le plafond est désactivé"`
	UserAgent    string `json:"userAgent" maxLength:"512" doc:"En-tête User-Agent envoyé aux serveurs ; celui d'un navigateur évite les refus (403) de certains hébergeurs"`
}

// DefaultUserAgent : celui de Chrome sous Windows. Certains hébergeurs (souvent derrière
// Cloudflare) refusent le « Go-http-client/1.1 » de Go avec un 403.
const DefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// System : intégration à Windows (zone de notification, démarrage, mise en veille).
type System struct {
	Tray           bool `json:"tray" doc:"Icône dans la zone de notification, à côté de l'horloge"`
	CloseToTray    bool `json:"closeToTray" doc:"Le bouton × (et Alt+F4) cache la fenêtre dans la zone de notification au lieu de quitter"`
	MinimizeToTray bool `json:"minimizeToTray" doc:"Le bouton — cache la fenêtre dans la zone de notification au lieu de la réduire dans la barre des tâches"`
	Autostart      bool `json:"autostart" doc:"Lancer avec Windows, à l'ouverture de la session (registre HKCU\\…\\Run, sans droits administrateur)"`
	StartHidden    bool `json:"startHidden" doc:"Lancé avec Windows : directement dans la zone de notification, sans fenêtre"`
	ResumeOnStart  bool `json:"resumeOnStart" doc:"À l'ouverture, reprendre les téléchargements interrompus par la fermeture (pas ceux mis en pause)"`
	PreventSleep   bool `json:"preventSleep" doc:"Empêcher la mise en veille de Windows pendant un téléchargement"`
	KeepScreenOn   bool `json:"keepScreenOn" doc:"Pendant un téléchargement, garder aussi l'écran allumé"`
}

type Journal struct {
	Enabled bool   `json:"enabled" doc:"Journal de chaque téléchargement (et son panneau)"`
	Level   string `json:"level" enum:"error,warn,info,debug" doc:"Niveau de détail"`
	Dir     string `json:"dir" doc:"Dossier des journaux (un fichier <id>.jsonl par téléchargement)"`
}

type Notify struct {
	DurationSec int                    `json:"durationSec" minimum:"2" maximum:"60" doc:"Durée d'affichage des notifications dans l'appli"`
	Events      map[string]NotifyEvent `json:"events" doc:"Par événement : dans l'appli, et/ou notification Windows"`
}

type NotifyEvent struct {
	App    bool `json:"app"`
	System bool `json:"system"`
}

// NotifyKinds : les événements qui peuvent déclencher une notification (même ordre que l'écran Réglages).
var NotifyKinds = []string{"done", "error", "linkDead", "exists", "missing", "doubtful", "queueDone", "apiError"}

type API struct {
	Enabled bool   `json:"enabled" doc:"Ouvre le port HTTP"`
	Addr    string `json:"addr" doc:"Adresse d'écoute, ex. 127.0.0.1:8787 (0.0.0.0:8787 pour Docker/WSL)"`
	Token   string `json:"token" doc:"Jeton exigé sur /api/* (Authorization: Bearer …)"`
	Docs    bool   `json:"docs" doc:"Publie /docs (Swagger UI) et /openapi.json"`
}

// Dev : appliqué seulement si config.ini contient onglet_dev = true (sinon conservé mais ignoré).
type Dev struct {
	TestFile bool   `json:"testFile" doc:"Publie /dev/testfile, fichier virtuel lent et instable pour les essais"`
	LogFile  string `json:"logFile" doc:"Journal technique (Wails + backend)"`
	LogLevel string `json:"logLevel" enum:"error,warn,info,debug,trace" doc:"Niveau du journal technique"`
}

// Palette des connexions par défaut : 16 teintes bien distinctes (pas de dégradé bleu-violet).
// Même ordre que le thème « Braise » côté interface.
var DefaultPalette = []string{
	"#ffb347", "#3dd6c8", "#ff6b5b", "#c5e663", "#5bbcff", "#ff7eb6", "#5fdc8b", "#f2e3c6",
	"#ffd38a", "#8fe9de", "#ff9e8f", "#e2f59e", "#9dd6ff", "#ffb3d4", "#9cebb6", "#c9b79c",
}

// DefaultPath : settings.json dans le dossier de l'exécutable.
func DefaultPath() (string, error) {
	d, err := ExeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "settings.json"), nil
}

// ExeDir est le dossier de l'exécutable : toutes les données de l'appli y sont rangées par défaut.
func ExeDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return filepath.Dir(exe), nil
}

// Initial est l'état écrit au tout premier lancement. Les champs absents d'un fichier
// existant (nouvelle version de l'appli) prennent aussi ces valeurs.
func Initial(settingsPath string) Settings {
	home, _ := os.UserHomeDir()
	base := filepath.Dir(settingsPath)
	return Settings{
		UI: UI{Lang: "auto", Visualizer: "bytemap", Theme: "braise", ConnPanel: true, SidePanel: true,
			Glass:  Glass{Effect: "acrylic", Opacity: 72, Grain: true, Rim: true, Panels: true},
			Custom: CustomTheme{Bg: "#0b0908", Accent: "#ffb347", Ok: "#3ddc97", Err: "#ff5a4e", Palette: slices.Clone(DefaultPalette)}},
		Downloads: Downloads{Dir: filepath.Join(home, "Downloads"), Connections: 8, Parts: 16, MaxActive: 3,
			StateFile: filepath.Join(base, "downloads.json"),
			BufferKiB: 1024, SyncMiB: 256, SyncDelaySec: 5, CheckEvery: 60, LimitMBps: 20,
			UserAgent: DefaultUserAgent},
		System:  System{Tray: true, StartHidden: true, ResumeOnStart: true, PreventSleep: true},
		Journal: Journal{Enabled: true, Level: "info", Dir: filepath.Join(base, "logs", "telechargements")},
		Notify: Notify{DurationSec: 6, Events: map[string]NotifyEvent{
			"done": {App: true, System: true}, "error": {App: true, System: true}, "linkDead": {App: true, System: true},
			"exists": {App: true}, "missing": {App: true}, "doubtful": {App: true}, "queueDone": {}, "apiError": {App: true},
		}},
		API: API{Enabled: true, Addr: "127.0.0.1:8787", Token: NewToken(), Docs: true},
		Dev: Dev{TestFile: true, LogFile: filepath.Join(base, "logs", "ngblays-downloader.log"), LogLevel: "info"},
	}
}

func NewToken() string {
	b := make([]byte, 24)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

var (
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	moduleID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`) // visualiseurs et thèmes : déclarés côté interface
)

func (s Settings) validate() error {
	var errs []error
	bad := func(f string, a ...any) { errs = append(errs, fmt.Errorf(f, a...)) }
	if ua := s.Downloads.UserAgent; strings.TrimSpace(ua) == "" || len(ua) > 512 || strings.ContainsAny(ua, "\r\n") {
		bad("User-Agent : une ligne non vide de 512 caractères au plus")
	}
	if !moduleID.MatchString(s.UI.Lang) {
		bad("langue : identifiant invalide %q", s.UI.Lang)
	}
	if !moduleID.MatchString(s.UI.Visualizer) {
		bad("visualiseur : identifiant invalide %q", s.UI.Visualizer)
	}
	if !moduleID.MatchString(s.UI.Theme) {
		bad("thème : identifiant invalide %q", s.UI.Theme)
	}
	if g := s.UI.Glass; !slices.Contains([]string{"acrylic", "mica", "tabbed", "clear"}, g.Effect) {
		bad("transparence : effet acrylic, mica, tabbed ou clear (%q)", g.Effect)
	} else if g.Opacity < 10 || g.Opacity > 100 {
		bad("transparence : opacité entre 10 et 100 %% (%d)", g.Opacity)
	}
	c := s.UI.Custom
	for name, v := range map[string]string{"fond": c.Bg, "accent": c.Accent, "succès": c.Ok, "erreur": c.Err} {
		if !hexColor.MatchString(v) {
			bad("thème personnalisé, couleur %s invalide : %q (#rrggbb attendu)", name, v)
		}
	}
	if len(c.Palette) != 16 {
		bad("thème personnalisé : 16 couleurs de connexion attendues, %d reçues", len(c.Palette))
	}
	for i, v := range c.Palette {
		if !hexColor.MatchString(v) {
			bad("thème personnalisé, couleur de la connexion %d invalide : %q", i+1, v)
		}
	}
	d := s.Downloads
	if !filepath.IsAbs(d.Dir) {
		bad("dossier de destination : chemin absolu attendu (%q)", d.Dir)
	}
	if d.TempDir != "" && !filepath.IsAbs(d.TempDir) {
		bad("dossier temporaire : chemin absolu attendu, ou vide (%q)", d.TempDir)
	}
	if d.Connections < 1 || d.Connections > 32 {
		bad("connexions : entre 1 et 32 (%d)", d.Connections)
	}
	if d.MaxActive < 1 || d.MaxActive > 16 {
		bad("téléchargements simultanés : entre 1 et 16 (%d)", d.MaxActive)
	}
	if d.Parts < 1 || d.Parts > 256 {
		bad("parties : entre 1 et 256 (%d)", d.Parts)
	}
	if !filepath.IsAbs(d.StateFile) || !strings.EqualFold(filepath.Ext(d.StateFile), ".json") {
		bad("fichier d'état : chemin absolu vers un fichier .json attendu (%q)", d.StateFile)
	}
	if !slices.Contains([]int{64, 128, 256, 512, 1024, 2048, 4096}, d.BufferKiB) {
		bad("tampon par connexion : 64, 128, 256, 512, 1024, 2048 ou 4096 Kio (%d)", d.BufferKiB)
	}
	if !slices.Contains([]int{64, 128, 256, 512, 1024, 2048}, d.SyncMiB) {
		bad("écriture forcée : 64, 128, 256, 512, 1024 ou 2048 Mio (%d)", d.SyncMiB)
	}
	if d.SyncDelaySec < 1 || d.SyncDelaySec > 60 {
		bad("délai d'écriture forcée : entre 1 et 60 s (%d)", d.SyncDelaySec)
	}
	if !slices.Contains([]int{0, 30, 60, 300, 600}, d.CheckEvery) {
		bad("vérification des fichiers : 0, 30, 60, 300 ou 600 s (%d)", d.CheckEvery)
	}
	if d.LimitMBps < 1 || d.LimitMBps > 10000 {
		bad("plafond de débit : entre 1 et 10000 Mo/s (%d)", d.LimitMBps)
	}
	j := s.Journal
	if !slices.Contains([]string{"error", "warn", "info", "debug"}, j.Level) {
		bad("journal : niveau error, warn, info ou debug (%q)", j.Level)
	}
	if !filepath.IsAbs(j.Dir) {
		bad("journal : dossier absolu attendu (%q)", j.Dir)
	}
	n := s.Notify
	if n.DurationSec < 2 || n.DurationSec > 60 {
		bad("notifications : durée entre 2 et 60 s (%d)", n.DurationSec)
	}
	for k := range n.Events {
		if !slices.Contains(NotifyKinds, k) {
			bad("notifications : événement inconnu %q", k)
		}
	}
	a := s.API
	if _, port, err := net.SplitHostPort(a.Addr); err != nil {
		bad("adresse de l'API invalide : %q (ex. 127.0.0.1:8787)", a.Addr)
	} else if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 {
		bad("port de l'API invalide : %q", port)
	}
	if a.Enabled && len(a.Token) < 16 {
		bad("jeton de l'API : 16 caractères minimum")
	}
	v := s.Dev
	if !filepath.IsAbs(v.LogFile) {
		bad("journal technique : chemin absolu attendu (%q)", v.LogFile)
	}
	if _, ok := core.ParseLevel(v.LogLevel); !ok {
		bad("journal technique : niveau error, warn, info, debug ou trace (%q)", v.LogLevel)
	}
	return errors.Join(errs...)
}

// clone copie les parties partagées (tableau, map) : l'appelant peut modifier sa copie.
func (s Settings) clone() Settings {
	s.UI.Custom.Palette = slices.Clone(s.UI.Custom.Palette)
	s.Notify.Events = maps.Clone(s.Notify.Events)
	return s
}

type Module struct {
	path   string
	mu     sync.Mutex // protège cur, file, forced
	upd    sync.Mutex // sérialise les mises à jour (hooks compris)
	cur    Settings   // valeurs appliquées (fichier + valeurs forcées par config.ini)
	file   Settings   // contenu de settings.json
	forced map[string]any
	emit   core.Emitter
	before []func(old, new Settings) error
	after  []func(old, new Settings)
	svc    *Service
}

// Open charge le fichier, ou le crée avec l'état initial s'il n'existe pas, puis applique
// les valeurs forcées par config.ini (force : chemin JSON → valeur).
func Open(path string, force map[string]string) (*Module, error) {
	m := &Module{path: path}
	m.svc = &Service{m: m}
	s := Initial(path)
	b, err := os.ReadFile(path)
	switch {
	case os.IsNotExist(err):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &s); err != nil { // part de l'état initial : les nouveaux champs ont une valeur
			return nil, fmt.Errorf("%s illisible : %w\n\nCorrige-le ou supprime-le (il sera recréé).", path, err)
		}
		for k := range s.Notify.Events { // événements d'une ancienne version
			if !slices.Contains(NotifyKinds, k) {
				delete(s.Notify.Events, k)
			}
		}
		if err := s.validate(); err != nil {
			return nil, fmt.Errorf("%s :\n%w\n\nCorrige-le ou supprime-le (il sera recréé).", path, err)
		}
	}
	m.file = s
	if err := m.save(); err != nil { // réécrit avec les éventuels nouveaux champs
		return nil, err
	}
	cur, forced, err := applyForced(s, force)
	if err != nil {
		return nil, fmt.Errorf("config.ini, section [forcer] :\n%w", err)
	}
	if err := cur.validate(); err != nil {
		return nil, fmt.Errorf("config.ini, section [forcer] : valeur refusée :\n%w", err)
	}
	m.cur, m.forced = cur, forced
	return m, nil
}

func (m *Module) Name() string                                     { return "settings" }
func (m *Module) Path() string                                     { return m.path }
func (m *Module) Start(_ context.Context, emit core.Emitter) error { m.emit = emit; return nil }
func (m *Module) Stop(context.Context) error                       { return nil }
func (m *Module) Bindings() []any                                  { return []any{m.svc} }
func (m *Module) Events() map[string]any                           { return map[string]any{EventChanged: Settings{}} }

// BeforeChange : appelé avant l'enregistrement ; une erreur annule le changement
// (ex. le nouveau port de l'API est déjà pris). AfterChange : appelé après.
func (m *Module) BeforeChange(f func(old, new Settings) error) { m.before = append(m.before, f) }
func (m *Module) AfterChange(f func(old, new Settings))        { m.after = append(m.after, f) }

func (m *Module) save() error {
	if err := os.MkdirAll(filepath.Dir(m.path), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m.file, "", "  ")
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil { // 0600 : le fichier contient le jeton
		return err
	}
	return os.Rename(tmp, m.path)
}

// Get : les valeurs appliquées (valeurs forcées comprises).
func (m *Module) Get() Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cur.clone()
}

// Forced : chemins des réglages actuellement imposés par config.ini.
func (m *Module) Forced() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Sorted(maps.Keys(m.forced))
}

func (m *Module) Update(s Settings) (Settings, error) {
	m.upd.Lock()
	defer m.upd.Unlock()
	old := m.Get()
	if s.Notify.Events == nil {
		s.Notify.Events = map[string]NotifyEvent{}
	}
	if err := s.validate(); err != nil {
		return old, err
	}
	for _, f := range m.before {
		if err := f(old, s); err != nil {
			return old, err
		}
	}
	m.mu.Lock()
	file, forced := keepForced(m.file, s, m.forced)
	prevFile, prevForced := m.file, m.forced
	m.file, m.forced, m.cur = file, forced, s.clone()
	err := m.save()
	if err != nil {
		m.file, m.forced = prevFile, prevForced
	}
	m.mu.Unlock()
	if err != nil {
		return s, fmt.Errorf("enregistrement de %s : %w", m.path, err)
	}
	for _, f := range m.after {
		f(old, s)
	}
	if m.emit != nil {
		m.emit.Emit(EventChanged, s)
	}
	return s, nil
}

type settingsOut struct{ Body Settings }
type settingsIn struct{ Body Settings }

func (m *Module) Routes(h core.HTTP) {
	tags := []string{"Réglages"}
	huma.Register(h.API, huma.Operation{OperationID: "get-settings", Method: http.MethodGet, Path: "/api/settings",
		Summary: "Lire les réglages", Description: "Valeurs appliquées, y compris celles forcées par config.ini.", Tags: tags},
		func(context.Context, *struct{}) (*settingsOut, error) { return &settingsOut{Body: m.Get()}, nil })
	huma.Register(h.API, huma.Operation{OperationID: "put-settings", Method: http.MethodPut, Path: "/api/settings",
		Summary: "Remplacer les réglages", Description: "Objet complet. Refusé (400) si une valeur est invalide ou si le nouveau port de l'API est occupé.", Tags: tags},
		func(_ context.Context, in *settingsIn) (*settingsOut, error) {
			s, err := m.Update(in.Body)
			if err != nil {
				return nil, huma.Error400BadRequest(err.Error())
			}
			return &settingsOut{Body: s}, nil
		})
}

// Service est la struct exposée au JS : window.go.settings.Service.*
type Service struct{ m *Module }

func (s *Service) Get() Settings                       { return s.m.Get() }
func (s *Service) Update(v Settings) (Settings, error) { return s.m.Update(v) }
func (s *Service) NewToken() string                    { return NewToken() }
func (s *Service) Path() string                        { return s.m.path }
func (s *Service) Forced() []string                    { return s.m.Forced() }

// Defaults : valeurs par défaut, pour les boutons « Par défaut » de l'écran Réglages (sans jeton).
func (s *Service) Defaults() Settings {
	d := Initial(s.m.path)
	d.API.Token = ""
	return d
}
