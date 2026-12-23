// Package torrent : module torrent (onglet Torrents) sur anacrolix/torrent.
package torrent

// Module torrent (onglet Torrents) : liste des torrents, file d'attente, seed, persistance, routes
// /api/torrents et méthodes de l'interface (window.go.torrent.Service). Indépendant du downloader HTTP.
//
//	engine.go      interface Engine : le reste du module ne connaît pas anacrolix
//	queue.go       états, file d'attente (N téléchargements actifs), fin du seed, relevés
//	state.go       torrents.json et copies des .torrent, à côté de l'exe
//	snapshot.go    lignes de la liste (événement torrent:list) et activité (pastille, info-bulle)
//	trackerlist.go listes de trackers lues sur des pages web
//
//	engine_anacrolix.go, handle.go   moteur réel (anacrolix)
//
// Le moteur est créé par la fabrique donnée à New quand il sert : au démarrage si la liste n'est pas
// vide, sinon au premier ajout (pas de port ouvert, de DHT ni d'invite du pare-feu Windows pour qui
// n'utilise pas les torrents). Il est recréé quand les réglages réseau ou fins changent
// (RestartEngine). S'il ne peut pas l'être (port pris…), les torrents passent en erreur et l'ajout
// est refusé (errNoEngine) ; « Reprendre » et l'ajout suivant réessaient.

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/platform/shell"
	"ngblays-downloader/internal/store"
)

const (
	tickEvery    = 500 * time.Millisecond // relevés, file d'attente, événement torrent:list (2 Hz)
	saveEvery    = 30 * time.Second       // enregistrement des compteurs (reçu, envoyé) pendant l'activité
	maxMetaBytes = 50 << 20               // taille maximale d'un fichier .torrent
)

var (
	errNotFound = errors.New("torrent inconnu")
	errConflict = errors.New("action impossible dans l'état actuel")
	errNoEngine = errors.New("moteur torrent indisponible")
	errExists   = errors.New("ce torrent est déjà dans la liste")
)

// Config : réglages relus à chaque relevé (Réglages → Torrents) ; tout s'applique à chaud.
type Config struct {
	Dir          string   // dossier des données des nouveaux torrents
	MaxActive    int      // téléchargements simultanés (le seed et la recherche des métadonnées ne comptent pas)
	AskFiles     bool     // attendre le choix des fichiers avant de télécharger
	UpLimitBps   int64    // plafond d'envoi, octets/s ; 0 = illimité
	SeedUntil    string   // done, ratio, always
	SeedRatio    float64  // seedUntil = ratio
	Trackers     []string // ajoutés aux torrents publics
	TrackerLists []string // pages de trackers (trackerlist.go)
}

// CheckConfig : appelé avant d'accepter de nouveaux réglages ; crée le dossier des torrents.
func CheckConfig(c Config) error {
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return fmt.Errorf("dossier des torrents : %w", err)
	}
	return nil
}

// item : un torrent de la liste. Protégé par Module.mu.
type item struct {
	id     string
	h      Handle // nil : pas chargé dans le moteur (voir err)
	magnet string
	name   string
	dir    string
	added  time.Time
	wanted []bool // nil : tous les fichiers
	chosen bool
	paused bool
	err    string // chargement impossible (moteur absent, .torrent illisible)

	rxBase, txBase int64 // cumuls des sessions précédentes
	wastedBase     int64
	completed      time.Time
	seedDone       bool
	recheck        bool // vérification des fichiers demandée, pas encore finie

	// durées et records, toutes sessions (panneau Général)
	downTime, seedTime time.Duration // passées à télécharger, à envoyer (seed)
	lastActive         time.Time     // dernier relevé avec un débit
	maxDown            float64

	meta      *Meta // nil avant les métadonnées
	gotMeta   bool  // métadonnées traitées (nom, trackers, copie du .torrent, choix des fichiers)
	metaSaved bool  // .torrent gardé en base
	mode      Mode
	state     State
	st        HandleStats
	rate      rateWindow
	down, up  float64
}

// EngineFactory crée le moteur (NewEngine avec les réglages du moment ; un faux dans les tests).
type EngineFactory func() (Engine, error)

type Module struct {
	cfg       func() Config
	db        *store.DB // data.db ; nil : rien n'est enregistré (tests)
	newEngine EngineFactory
	engine    Engine
	engineErr string // création du moteur impossible
	restartMu sync.Mutex
	list      *trackerLister
	svc       *Service
	opened    openedQueue // ouverts par Windows (open.go)

	mu        sync.Mutex
	items     []*item
	emit      core.Emitter
	ctx       context.Context
	stop      context.CancelFunc
	done      chan struct{}
	dirty     bool // liste à enregistrer
	changed   bool // liste à republier même si rien n'est actif
	savedAt   time.Time
	upLimit   int64
	lastTrack []string // trackers déjà ajoutés aux torrents
	loadErr   string
	saveMu    sync.Mutex          // protège saved
	saved     map[string]savedRow // ce qui est en base (writeList)
	lastTick  time.Time           // relevé précédent (durées de téléchargement et de seed)
}

// New : db = data.db (liste, .torrent, listes de trackers ; nil : rien n'est enregistré).
// newEngine nil : aucun torrent ne peut être chargé.
func New(db *store.DB, newEngine EngineFactory, cfg func() Config) *Module {
	m := &Module{cfg: cfg, db: db, newEngine: newEngine, upLimit: -1, saved: map[string]savedRow{}}
	m.svc = &Service{m: m}
	m.list = newTrackerLister(db, func() []string { return m.cfg().TrackerLists })
	return m
}

func (m *Module) Name() string    { return "torrents" }
func (m *Module) Bindings() []any { return []any{m.svc} }
func (m *Module) Events() map[string]any {
	return map[string]any{EventList: ListEvent{}, EventTrackerLists: TrackerLists{}, EventOpened: struct{}{}, core.EventNotify: core.Note{}}
}

func (m *Module) Start(ctx context.Context, emit core.Emitter) error {
	m.ctx, m.emit = ctx, emit
	m.list.emit = func(l TrackerLists) { emit.Emit(EventTrackerLists, l) }
	go m.list.run(ctx, m.TrackersChanged)
	m.load()
	tctx, stop := context.WithCancel(ctx)
	m.stop, m.done = stop, make(chan struct{})
	go m.loop(tctx)
	return nil
}

// startEngine crée le moteur s'il n'existe pas ; en cas d'échec, l'erreur est gardée pour les
// torrents et l'ajout. Les torrents de la liste restés sans moteur (échec précédent) y sont
// rechargés. mu tenu (sauf dans load, avant le démarrage de la boucle).
func (m *Module) startEngine() {
	if m.engine != nil || m.newEngine == nil {
		return
	}
	defer m.reloadLocked()
	m.engineErr, m.upLimit, m.lastTrack = "", -1, nil // plafond et trackers appliqués au prochain relevé
	e, err := m.newEngine()
	if err != nil {
		m.engineErr = err.Error()
		core.Log.Errorf("torrents : %v", err)
		return
	}
	m.engine = e
}

// reloadLocked recharge dans le moteur les torrents qui n'y sont pas, en gardant leur état affiché
// jusqu'au prochain relevé.
func (m *Module) reloadLocked() {
	if m.engine == nil {
		return
	}
	for _, it := range m.items {
		if it.h == nil { // en place : resume et les autres appelants gardent ce pointeur
			state := it.state
			*it = *m.restore(it.record())
			it.state = state
			m.changed = true
		}
	}
}

// noEngine : pourquoi aucun torrent ne peut être chargé.
func (m *Module) noEngine() error {
	if m.engineErr != "" {
		return fmt.Errorf("%w : %s", errNoEngine, m.engineErr)
	}
	return errNoEngine
}

// load relit la liste et recharge les torrents dans le moteur (créé s'il y en a).
func (m *Module) load() {
	if m.db == nil {
		return
	}
	recs, err := readRecords(m.db)
	if len(recs) > 0 {
		m.startEngine()
	}
	if err != nil { // la liste n'est pas écrasée : on n'enregistre rien tant qu'elle n'est pas relue
		m.loadErr = err.Error()
		core.Log.Errorf("torrents : %v", err)
	} else if _, err := m.db.Exec("DELETE FROM torrent_meta WHERE id NOT IN (SELECT id FROM torrents)"); err != nil {
		core.Log.Warnf("torrents : %v", err) // .torrent d'un torrent retiré avant d'avoir été enregistré
	}
	m.mu.Lock()
	for i, r := range recs {
		m.saved[r.ID] = rowOf(i, r)
		m.items = append(m.items, m.restore(r))
	}
	m.changed = true
	m.mu.Unlock()
}

// LoadImported ajoute à la liste les torrents que l'import des anciennes données (legacy.go) vient
// d'écrire en base, à la suite de ceux qui y sont déjà.
func (m *Module) LoadImported() {
	if m.db == nil {
		return
	}
	recs, err := readRecords(m.db)
	if err != nil {
		core.Log.Errorf("torrents importés : %v", err)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	have := make(map[string]bool, len(m.items))
	for _, it := range m.items {
		have[it.id] = true
	}
	var add []record
	for _, r := range recs {
		if !have[r.ID] {
			add = append(add, r)
		}
	}
	if len(add) == 0 {
		return
	}
	m.startEngine()
	m.saveMu.Lock()
	for _, r := range add {
		m.saved[r.ID] = savedRow{pos: -1} // réécrit à sa place au prochain enregistrement
		m.items = append(m.items, m.restore(r))
	}
	m.saveMu.Unlock()
	m.scheduleLocked(m.cfg())
	m.dirty, m.changed = true, true
}

// restore recharge un torrent enregistré : depuis sa copie du .torrent si elle existe, sinon son magnet.
func (m *Module) restore(r record) *item {
	it := &item{id: r.ID, magnet: r.Magnet, name: r.Name, dir: r.Dir, added: r.Added, wanted: r.Wanted,
		chosen: r.Chosen, paused: r.Paused, rxBase: r.Rx, txBase: r.Tx, wastedBase: r.Wasted, completed: r.Completed,
		seedDone: r.SeedDone, downTime: secs(r.DownSec), seedTime: secs(r.SeedSec), lastActive: r.LastActive, maxDown: r.MaxDown}
	if m.engine == nil {
		it.err = m.noEngine().Error()
		return it
	}
	src := Source{Magnet: r.Magnet, Dir: r.Dir}
	if m.db != nil {
		b, err := readMeta(m.db, r.ID)
		if err != nil {
			core.Log.Warnf("torrent %s : .torrent gardé illisible : %v", r.ID, err)
		}
		src.Meta, it.metaSaved = b, b != nil
	}
	h, _, err := m.engine.Add(src)
	if err != nil {
		it.err = err.Error()
		core.Log.Warnf("torrent %s (%s) : %v", r.Name, r.ID, err)
		return it
	}
	it.h = h
	return it
}

func (m *Module) Stop(ctx context.Context) error {
	if m.stop != nil {
		m.stop()
		select {
		case <-m.done:
		case <-ctx.Done():
		}
	}
	m.save()
	m.restartMu.Lock()
	defer m.restartMu.Unlock()
	m.mu.Lock()
	e := m.engine
	m.engine = nil
	m.mu.Unlock()
	if e != nil {
		return e.Close()
	}
	return nil
}

// RestartEngine : réglages réseau ou fins changés. Le moteur est fermé (annonces « stopped »
// comprises : quelques secondes), recréé, et chaque torrent y est rechargé dans son état.
func (m *Module) RestartEngine() {
	m.restartMu.Lock()
	defer m.restartMu.Unlock()
	m.mu.Lock()
	old := m.engine
	if old == nil && (m.newEngine == nil || len(m.items) == 0) { // créé au prochain ajout, avec les nouveaux réglages
		m.engineErr = ""
		m.mu.Unlock()
		return
	}
	// Sans moteur, le relevé saute ces torrents : leurs cumuls (record) restent ceux d'avant.
	for _, it := range m.items {
		it.h, it.err = nil, "redémarrage du moteur torrent"
	}
	m.engine, m.changed = nil, true
	m.mu.Unlock()
	if old != nil {
		if err := old.Close(); err != nil {
			core.Log.Warnf("torrents : fermeture du moteur : %v", err)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.engine = nil
	m.startEngine() // recharge chaque torrent (reloadLocked)
	// plafond, trackers, métadonnées et modes : au prochain relevé (tick), comme au démarrage
	m.changed = true
	core.Log.Infof("torrents : moteur redémarré (%d torrents)", len(m.items))
}

// TrackersChanged : trackers des réglages ou des listes changés : les ajouter aux torrents publics.
func (m *Module) TrackersChanged() {
	m.list.changed()
	m.mu.Lock()
	m.lastTrack = nil // ajoutés au prochain relevé
	m.mu.Unlock()
}

// Reschedule : réglages de la file ou du seed changés ; appliqués au prochain relevé, sans attendre.
func (m *Module) Reschedule() {
	m.mu.Lock()
	m.scheduleLocked(m.cfg())
	m.changed = true
	m.mu.Unlock()
}

func (m *Module) find(id string) (*item, error) {
	for _, it := range m.items {
		if it.id == id {
			return it, nil
		}
	}
	return nil, fmt.Errorf("%w : %s", errNotFound, id)
}

// AddIn : un torrent à ajouter.
type AddIn struct {
	Source  string `json:"source,omitempty" doc:"Lien magnet, empreinte (40 caractères hexadécimaux) ou chemin d'un fichier .torrent"`
	Torrent []byte `json:"torrent,omitempty" doc:"Contenu d'un fichier .torrent (base64 dans l'API), à la place de source"`
	Paused  bool   `json:"paused,omitempty" doc:"Ajouter en pause"`
}

var hexHash = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// source : magnet ou contenu d'un .torrent, à partir de ce qu'on a collé ou choisi.
func source(in AddIn) (Source, error) {
	if len(in.Torrent) > 0 {
		if len(in.Torrent) > maxMetaBytes {
			return Source{}, errors.New("fichier .torrent trop gros")
		}
		return Source{Meta: in.Torrent}, nil
	}
	src := strings.Trim(strings.TrimSpace(in.Source), `"`)
	switch {
	case src == "":
		return Source{}, errors.New("lien magnet ou fichier .torrent manquant")
	case hexHash.MatchString(src):
		return Source{Magnet: "magnet:?xt=urn:btih:" + strings.ToLower(src)}, nil
	case strings.HasPrefix(strings.ToLower(src), "magnet:"):
		return Source{Magnet: src}, nil
	}
	fi, err := os.Stat(src)
	if err != nil || fi.IsDir() {
		return Source{}, fmt.Errorf("ni lien magnet ni fichier .torrent : %s", src)
	}
	if fi.Size() > maxMetaBytes {
		return Source{}, errors.New("fichier .torrent trop gros")
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return Source{}, err
	}
	return Source{Meta: b}, nil
}

func (m *Module) add(in AddIn) (string, error) {
	src, err := source(in)
	if err != nil {
		return "", err
	}
	c := m.cfg()
	src.Dir = c.Dir
	if err := CheckConfig(c); err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.startEngine()
	if m.engine == nil {
		return "", m.noEngine()
	}
	h, isNew, err := m.engine.Add(src)
	if err != nil {
		return "", fmt.Errorf("torrent refusé : %w", err)
	}
	if !isNew {
		return h.InfoHash(), fmt.Errorf("%w (%s)", errExists, h.InfoHash())
	}
	if _, err := hex.DecodeString(h.InfoHash()); err != nil || len(h.InfoHash()) != 40 {
		h.Drop(false)
		return "", fmt.Errorf("empreinte invalide renvoyée par le moteur : %q", h.InfoHash())
	}
	it := &item{id: h.InfoHash(), h: h, magnet: h.Magnet(), dir: c.Dir, added: time.Now(), paused: in.Paused}
	it.name = it.id
	select {
	case <-h.GotInfo(): // .torrent : nom et fichiers tout de suite
		m.gotMetaLocked(it, c, mergeTrackers(c.Trackers, m.list.trackers()))
	default:
	}
	m.items = append(m.items, it)
	m.scheduleLocked(c)
	m.dirty, m.changed = true, true
	core.Log.Infof("torrent ajouté : %s dans %s", it.id, c.Dir)
	return it.id, nil
}

func (m *Module) pause(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, err := m.find(id)
	if err != nil {
		return err
	}
	if it.paused {
		return nil
	}
	if it.state == StateDone || it.state == StateError {
		return fmt.Errorf("%w : %s", errConflict, it.state)
	}
	it.paused = true
	m.scheduleLocked(m.cfg())
	m.dirty, m.changed = true, true
	return nil
}

// resume : reprend un torrent en pause, relance le seed d'un torrent fini, ou réessaie le chargement
// d'un torrent en erreur.
func (m *Module) resume(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, err := m.find(id)
	if err != nil {
		return err
	}
	if it.h == nil {
		m.startEngine() // il a pu échouer au démarrage (port pris…)
		r := it.record()
		*it = *m.restore(r)
		if it.h == nil {
			m.changed = true
			return errors.New(it.err)
		}
	}
	it.paused, it.seedDone = false, false
	m.scheduleLocked(m.cfg())
	m.dirty, m.changed = true, true
	return nil
}

// recheck : revérifie les fichiers d'un torrent. Il est chargé sans échange (ModeCheck) le temps de la
// vérification, même en pause ou fini, puis reprend son état.
func (m *Module) recheck(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, err := m.find(id)
	if err != nil {
		return err
	}
	switch {
	case it.h == nil:
		return fmt.Errorf("%w : %s", errConflict, it.state)
	case it.meta == nil:
		return fmt.Errorf("%w : métadonnées pas encore reçues", errConflict)
	case it.recheck:
		return nil
	}
	it.recheck = true
	m.scheduleLocked(m.cfg()) // ModeCheck : le torrent est chargé
	if err := it.h.Recheck(); err != nil {
		it.recheck = false
		m.scheduleLocked(m.cfg())
		return err
	}
	it.st.Rechecking, it.st.Checking = true, true
	m.changed = true
	return nil
}

// revealPath : ce que l'explorateur montre pour un torrent : son fichier ou son dossier racine s'il
// existe, sinon son dossier de données.
func (m *Module) revealPath(id string) (string, bool, error) {
	m.mu.Lock()
	it, err := m.find(id)
	if err != nil {
		m.mu.Unlock()
		return "", false, err
	}
	dir, meta := it.dir, it.meta
	m.mu.Unlock()
	if meta != nil && len(meta.Files) > 0 {
		root, _, _ := strings.Cut(meta.Files[0].Path, "/")
		if p := filepath.Join(dir, filepath.FromSlash(root)); root != "" {
			if _, err := os.Stat(p); err == nil {
				return p, true, nil
			}
		}
	}
	if _, err := os.Stat(dir); err != nil {
		return "", false, fmt.Errorf("le dossier n'existe pas (encore) : %s", dir)
	}
	return dir, false, nil
}

func (m *Module) pauseAll() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, it := range m.items {
		if !it.paused && it.state != StateDone && it.state != StateError {
			it.paused = true
			n++
		}
	}
	if n > 0 {
		m.scheduleLocked(m.cfg())
		m.dirty, m.changed = true, true
	}
	return n
}

func (m *Module) resumeAll() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, it := range m.items {
		if it.paused && it.h != nil {
			it.paused = false
			n++
		}
	}
	if n > 0 {
		m.scheduleLocked(m.cfg())
		m.dirty, m.changed = true, true
	}
	return n
}

// remove retire un torrent de la liste ; deleteFiles : efface aussi ses fichiers.
func (m *Module) remove(id string, deleteFiles bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, err := m.find(id)
	if err != nil {
		return err
	}
	if it.h != nil {
		if err := it.h.Drop(deleteFiles); err != nil {
			return fmt.Errorf("suppression de %s : %w", it.name, err)
		}
	}
	m.items = slices.DeleteFunc(m.items, func(x *item) bool { return x == it })
	if m.db != nil { // la ligne de la liste part au prochain enregistrement ; le .torrent tout de suite
		if _, err := m.db.Exec("DELETE FROM torrent_meta WHERE id = ?", id); err != nil {
			core.Log.Warnf("torrent %s : %v", id, err)
		}
	}
	m.scheduleLocked(m.cfg())
	m.dirty, m.changed = true, true
	return nil
}

// setFiles : fichiers à télécharger (au moins un), dans l'ordre des métadonnées. Vaut aussi
// confirmation du choix pour un torrent qui l'attend.
func (m *Module) setFiles(id string, wanted []bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, err := m.find(id)
	if err != nil {
		return err
	}
	if it.meta == nil || it.h == nil {
		return fmt.Errorf("%w : métadonnées pas encore reçues", errConflict)
	}
	if len(wanted) != len(it.meta.Files) {
		return fmt.Errorf("%d fichiers attendus, %d reçus", len(it.meta.Files), len(wanted))
	}
	if !slices.Contains(wanted, true) {
		return errors.New("choisis au moins un fichier")
	}
	it.wanted, it.chosen = slices.Clone(wanted), true
	if !slices.Contains(wanted, false) {
		it.wanted = nil
	}
	it.h.SetFiles(it.wantedOrAll())
	if it.completed.IsZero() || it.st.Done < it.st.Wanted {
		it.seedDone = false
	}
	m.scheduleLocked(m.cfg())
	m.dirty, m.changed = true, true
	return nil
}

func (it *item) wantedOrAll() []bool {
	if it.wanted != nil {
		return slices.Clone(it.wanted)
	}
	w := make([]bool, len(it.meta.Files))
	for i := range w {
		w[i] = true
	}
	return w
}

func (it *item) record() record {
	return record{ID: it.id, Magnet: it.magnet, Name: it.name, Dir: it.dir, Added: it.added, Wanted: it.wanted,
		Chosen: it.chosen, Paused: it.paused, Rx: it.rxBase + it.st.Rx, Tx: it.txBase + it.st.Tx,
		Wasted: it.wastedBase + it.st.Wasted, Completed: it.completed, SeedDone: it.seedDone,
		DownSec: it.downTime.Seconds(), SeedSec: it.seedTime.Seconds(), LastActive: it.lastActive, MaxDown: it.maxDown}
}

func secs(s float64) time.Duration { return time.Duration(max(0, s) * float64(time.Second)) }

// save enregistre ce qui a changé dans la liste.
func (m *Module) save() {
	m.mu.Lock()
	if m.loadErr != "" || m.db == nil {
		m.mu.Unlock()
		return
	}
	recs := make([]record, 0, len(m.items))
	for _, it := range m.items {
		recs = append(recs, it.record())
	}
	m.dirty, m.savedAt = false, time.Now()
	m.mu.Unlock()
	m.saveMu.Lock()
	defer m.saveMu.Unlock()
	if err := writeList(m.db, m.saved, recs); err != nil {
		core.Log.Errorf("torrents : %v", err)
	}
}

// torrentFile : le .torrent d'un torrent et le nom à lui donner.
func (m *Module) torrentFile(id string) ([]byte, string, error) {
	m.mu.Lock()
	it, err := m.find(id)
	var b []byte
	name := id
	if err == nil {
		if it.name != "" {
			name = it.name
		}
		if it.h != nil {
			b = it.h.MetaBytes()
		}
	}
	m.mu.Unlock()
	if err != nil {
		return nil, "", err
	}
	if len(b) == 0 && m.db != nil {
		if b, err = readMeta(m.db, id); err != nil {
			return nil, "", err
		}
	}
	if len(b) == 0 {
		return nil, "", fmt.Errorf("%w : métadonnées pas encore reçues", errConflict)
	}
	return b, safeFileName(name) + ".torrent", nil
}

// safeFileName : nom utilisable sous Windows (caractères interdits remplacés).
func safeFileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, s)
	s = strings.TrimRight(s, ". ")
	if s == "" {
		return "torrent"
	}
	return s
}

// saveTorrentFile écrit le .torrent d'un torrent dans path (« Enregistrer le .torrent »).
func (m *Module) saveTorrentFile(id, path string) error {
	b, _, err := m.torrentFile(id)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// Busy : un torrent télécharge ou cherche ses métadonnées (empêcher la mise en veille). Le seed seul
// ne l'empêche pas.
func (m *Module) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if it.state == StateDownloading || it.state == StateMetadata || it.state == StateChecking {
			return true
		}
	}
	return false
}

func (m *Module) PauseAll() int  { return m.pauseAll() }
func (m *Module) ResumeAll() int { return m.resumeAll() }

// ---------- API HTTP (documentée automatiquement dans /docs) ----------

func httpErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, errConflict), errors.Is(err, errExists):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, errNoEngine):
		return huma.Error503ServiceUnavailable(err.Error())
	}
	return huma.Error400BadRequest(err.Error())
}

// idPath : entrée des routes /api/torrents/{id}/… sans corps (voir le downloader : ne pas l'intégrer).
type idPath struct {
	ID string `path:"id" doc:"Empreinte du torrent (40 caractères hexadécimaux)"`
}

func (m *Module) Routes(h core.HTTP) {
	api, tags := h.API, []string{"Torrents"}
	op := func(id, method, path, sum, desc string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: sum, Description: desc, Tags: tags, DefaultStatus: status}
	}

	type listOut struct{ Body []Row }
	huma.Register(api, op("list-torrents", http.MethodGet, "/api/torrents", "Lister les torrents",
		"Dans l'ordre de la file. Les changements arrivent par l'événement torrent:list (2 Hz pendant l'activité).", 0),
		func(context.Context, *struct{}) (*listOut, error) {
			return &listOut{Body: m.rows()}, nil
		})

	type addIn struct{ Body AddIn }
	type addOut struct {
		Body struct {
			ID string `json:"id" doc:"Empreinte du torrent"`
		}
	}
	huma.Register(api, op("add-torrent", http.MethodPost, "/api/torrents", "Ajouter un torrent",
		"Magnet, empreinte, chemin d'un .torrent sur la machine, ou contenu d'un .torrent en base64. "+
			"Le torrent cherche ses métadonnées, attend le choix des fichiers si Réglages → Torrents le demande, puis entre dans la file. "+
			"409 s'il est déjà dans la liste, 503 si le moteur torrent n'est pas disponible.", http.StatusAccepted),
		func(_ context.Context, in *addIn) (*addOut, error) {
			id, err := m.add(in.Body)
			if err != nil {
				return nil, httpErr(err)
			}
			o := &addOut{}
			o.Body.ID = id
			return o, nil
		})

	huma.Register(api, op("pause-torrent", http.MethodPost, "/api/torrents/{id}/pause", "Mettre un torrent en pause", "", http.StatusAccepted),
		func(_ context.Context, in *idPath) (*struct{}, error) { return nil, httpErr(m.pause(in.ID)) })
	huma.Register(api, op("resume-torrent", http.MethodPost, "/api/torrents/{id}/resume", "Reprendre un torrent",
		"Reprend un torrent en pause, relance le seed d'un torrent fini, ou réessaie de charger un torrent en erreur.", http.StatusAccepted),
		func(_ context.Context, in *idPath) (*struct{}, error) { return nil, httpErr(m.resume(in.ID)) })
	huma.Register(api, op("recheck-torrent", http.MethodPost, "/api/torrents/{id}/recheck", "Revérifier les fichiers d'un torrent",
		"Relit chaque pièce sur le disque (état checking pendant la vérification, sans échange avec les pairs), "+
			"puis le torrent reprend son état : les pièces manquantes ou abîmées sont retéléchargées. "+
			"409 avant l'arrivée des métadonnées.", http.StatusAccepted),
		func(_ context.Context, in *idPath) (*struct{}, error) { return nil, httpErr(m.recheck(in.ID)) })

	type removeIn struct {
		ID          string `path:"id" doc:"Empreinte du torrent"`
		DeleteFiles bool   `query:"deleteFiles" doc:"Effacer aussi les fichiers téléchargés"`
	}
	huma.Register(api, op("remove-torrent", http.MethodDelete, "/api/torrents/{id}", "Retirer un torrent", "", http.StatusNoContent),
		func(_ context.Context, in *removeIn) (*struct{}, error) {
			return nil, httpErr(m.remove(in.ID, in.DeleteFiles))
		})

	type filesOut struct{ Body []FileRow }
	huma.Register(api, op("get-torrent-files", http.MethodGet, "/api/torrents/{id}/files", "Fichiers d'un torrent",
		"Vide avant l'arrivée des métadonnées.", 0),
		func(_ context.Context, in *idPath) (*filesOut, error) {
			f, err := m.files(in.ID)
			if err != nil {
				return nil, httpErr(err)
			}
			return &filesOut{Body: f}, nil
		})
	type setFilesIn struct {
		ID   string `path:"id" doc:"Empreinte du torrent"`
		Body struct {
			Wanted []bool `json:"wanted" doc:"Un booléen par fichier, dans l'ordre de GET …/files ; au moins un vrai"`
		}
	}
	huma.Register(api, op("set-torrent-files", http.MethodPut, "/api/torrents/{id}/files", "Choisir les fichiers à télécharger",
		"Confirme aussi le choix d'un torrent qui l'attend (état files).", http.StatusAccepted),
		func(_ context.Context, in *setFilesIn) (*struct{}, error) {
			return nil, httpErr(m.setFiles(in.ID, in.Body.Wanted))
		})

	type peersOut struct{ Body []PeerInfo }
	huma.Register(api, op("get-torrent-peers", http.MethodGet, "/api/torrents/{id}/peers", "Pairs connectés d'un torrent",
		"Relevé du moment ; vide si le torrent n'est pas chargé.", 0),
		func(_ context.Context, in *idPath) (*peersOut, error) {
			p, err := m.peers(in.ID)
			if err != nil {
				return nil, httpErr(err)
			}
			return &peersOut{Body: p}, nil
		})
	type lostOut struct{ Body LostList }
	huma.Register(api, op("get-torrent-lost-peers", http.MethodGet, "/api/torrents/{id}/lost", "Pairs perdus d'un torrent",
		"Dernières connexions fermées (500 au plus), la plus récente d'abord, avec la raison de la fermeture. "+
			"Gardées pour la session ; pas celles coupées par une pause.", 0),
		func(_ context.Context, in *idPath) (*lostOut, error) {
			l, err := m.lost(in.ID)
			if err != nil {
				return nil, httpErr(err)
			}
			return &lostOut{Body: l}, nil
		})
	type trackersOut struct{ Body []TrackerRow }
	huma.Register(api, op("get-torrent-trackers", http.MethodGet, "/api/torrents/{id}/trackers", "Trackers d'un torrent",
		"Ceux du torrent et ceux ajoutés par les réglages (torrents publics). Vide si le torrent n'est pas chargé.", 0),
		func(_ context.Context, in *idPath) (*trackersOut, error) {
			t, err := m.trackers(in.ID)
			if err != nil {
				return nil, httpErr(err)
			}
			return &trackersOut{Body: t}, nil
		})

	type torrentFileOut struct {
		ContentType        string `header:"Content-Type"`
		ContentDisposition string `header:"Content-Disposition"`
		Body               []byte
	}
	huma.Register(api, op("get-torrent-file", http.MethodGet, "/api/torrents/{id}/torrent", "Fichier .torrent d'un torrent",
		"Les métadonnées du torrent (application/x-bittorrent). 409 avant leur arrivée.", 0),
		func(_ context.Context, in *idPath) (*torrentFileOut, error) {
			b, name, err := m.torrentFile(in.ID)
			if err != nil {
				return nil, httpErr(err)
			}
			return &torrentFileOut{ContentType: "application/x-bittorrent",
				ContentDisposition: mime.FormatMediaType("attachment", map[string]string{"filename": name}), Body: b}, nil
		})

	type listsOut struct{ Body TrackerLists }
	huma.Register(api, op("get-tracker-lists", http.MethodGet, "/api/torrents/trackerlists", "Lire les listes de trackers",
		"Trackers lus sur les pages réglées dans torrents.trackerLists (copie locale).", 0),
		func(context.Context, *struct{}) (*listsOut, error) { return &listsOut{Body: m.list.get()}, nil })
	huma.Register(api, op("refresh-tracker-lists", http.MethodPost, "/api/torrents/trackerlists/refresh", "Relire les listes de trackers",
		"Relit toutes les pages tout de suite. 400 si aucune adresse n'est réglée ou si une lecture échoue (les listes précédentes sont gardées).", 0),
		func(ctx context.Context, _ *struct{}) (*listsOut, error) {
			l, err := m.list.refreshAll(ctx)
			if err != nil {
				return nil, huma.Error400BadRequest(err.Error())
			}
			m.TrackersChanged()
			return &listsOut{Body: l}, nil
		})
}

// ---------- méthodes exposées au JS : window.go.torrent.Service.* ----------

type Service struct{ m *Module }

// Add ajoute un torrent et renvoie son empreinte.
func (s *Service) Add(in AddIn) (string, error)             { return s.m.add(in) }
func (s *Service) Pause(id string) error                    { return s.m.pause(id) }
func (s *Service) Resume(id string) error                   { return s.m.resume(id) }
func (s *Service) Remove(id string, deleteFiles bool) error { return s.m.remove(id, deleteFiles) }
func (s *Service) SetFiles(id string, wanted []bool) error  { return s.m.setFiles(id, wanted) }
func (s *Service) Files(id string) ([]FileRow, error)       { return s.m.files(id) }
func (s *Service) Peers(id string) ([]PeerInfo, error)      { return s.m.peers(id) }
func (s *Service) Trackers(id string) ([]TrackerRow, error) { return s.m.trackers(id) }
func (s *Service) Lost(id string) (LostList, error)         { return s.m.lost(id) }
func (s *Service) Recheck(id string) error                  { return s.m.recheck(id) }

// Reveal ouvre l'explorateur sur le fichier ou le dossier racine du torrent (son dossier de données
// s'il n'existe pas encore).
func (s *Service) Reveal(id string) error {
	p, sel, err := s.m.revealPath(id)
	if err != nil {
		return err
	}
	if sel {
		return shell.Reveal(p)
	}
	return shell.OpenDir(p)
}

// TorrentFileName : nom proposé pour « Enregistrer le .torrent » ("" avant les métadonnées).
func (s *Service) TorrentFileName(id string) string {
	_, name, err := s.m.torrentFile(id)
	if err != nil {
		return ""
	}
	return name
}

// SaveTorrentFile écrit le .torrent d'un torrent dans path (choisi par l'utilisateur).
func (s *Service) SaveTorrentFile(id, path string) error { return s.m.saveTorrentFile(id, path) }

// TakeOpened : torrents ouverts par Windows (fichier .torrent, lien magnet:) pas encore montrés, retirés
// de l'attente. L'interface l'appelle en arrivant et à chaque événement torrent:opened.
func (s *Service) TakeOpened() []Opened { return s.m.takeOpened() }

// List : la liste à l'ouverture de l'onglet ; ensuite, événement torrent:list.
func (s *Service) List() ListEvent { return s.m.listEvent() }

// TrackerLists : listes de trackers lues sur les pages des réglages (ensuite, événement torrent:trackerlists).
func (s *Service) TrackerLists() TrackerLists { return s.m.list.get() }

// RefreshTrackerLists relit toutes les pages tout de suite. En cas d'échec, les listes précédentes sont gardées.
func (s *Service) RefreshTrackerLists() (TrackerLists, error) {
	l, err := s.m.list.refreshAll(s.m.ctx)
	s.m.TrackersChanged()
	return l, err
}
