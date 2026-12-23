// Package downloader télécharge des fichiers en plusieurs connexions HTTP Range.
//
//   - Le fichier est découpé en N parties ; C connexions prennent les parties libres dans l'ordre,
//     puis une connexion qui n'a plus rien à faire reprend la moitié de la plus grosse partie restante.
//   - Coupures : reprises automatiques ; lien mort : échec « link », l'interface propose un nouveau lien.
//   - La liste est enregistrée dans un fichier JSON : après une fermeture, chaque téléchargement
//     inachevé réapparaît « en pause » et reprend exactement là où il s'était arrêté (raccord vérifié).
//   - Au plus « maxActive » téléchargements tournent en même temps, les autres attendent dans la file.
//
// Il publie un instantané de tous les téléchargements environ 10 fois par seconde
// (événement « downloader:snapshot ») : l'interface anime entre deux instantanés.
package downloader

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/platform/shell"
	"ngblays-downloader/internal/store"
)

const (
	EventSnapshot = "downloader:snapshot"
	tick          = 100 * time.Millisecond
	resumeDelay   = 2 * time.Second  // reprise automatique au démarrage (Config.ResumeOnStart)
	saveEvery     = 30 * time.Second // en plus des enregistrements après chaque écriture forcée et changement d'état
	syncTick      = 200 * time.Millisecond
	fullEvery     = 5 * time.Second // liste complète périodique pendant un téléchargement (filet de sécurité)
)

// Config : la partie des réglages qui concerne le module, relue à chaque usage (changements à chaud).
type Config struct {
	Dir         string // dossier de destination des nouveaux téléchargements
	TempDir     string // dossier des .part ("" = à côté du fichier final)
	Connections int    // connexions par téléchargement (défaut du formulaire)
	Parts       int    // parties initiales par téléchargement (défaut du formulaire)
	MaxActive   int    // téléchargements simultanés
	DevTestFile bool   // publie /dev/testfile

	BufferSize int           // tampon de chaque connexion (octets)
	SyncBytes  int64         // écriture forcée sur le disque après ce volume…
	SyncDelay  time.Duration // … ou ce délai
	CheckEvery time.Duration // vérification de la présence des fichiers (0 = jamais)

	UserAgent     string // en-tête User-Agent de toutes les requêtes
	LimitBps      int64  // plafond de débit global, toutes connexions confondues (octets/s, 0 = aucun)
	ResumeOnStart bool   // au démarrage, relance ce que la fermeture a interrompu
	TorrentLinks  string // fichier .torrent : TorrentLinksAsk (ou vide), TorrentLinksSend, TorrentLinksDownload (torrent.go)

	JournalOn    bool
	JournalLevel string // error, warn, info, debug
}

// SnapshotEvent est la charge utile de l'événement downloader:snapshot (10 fois par seconde
// pendant un téléchargement). Full : la liste complète, dans l'ordre. Sinon, seulement les
// téléchargements actifs et ceux qui viennent de cesser de l'être : les autres n'ont pas changé.
type SnapshotEvent struct {
	Full      bool       `json:"full" doc:"true : liste complète (remplace la précédente). false : seulement les téléchargements actifs ou qui viennent de changer d'état, à fusionner par id"`
	Downloads []Snapshot `json:"downloads"`
}

// Light : version sans connexions ni plages, pour les clients qui n'animent rien.
func (e SnapshotEvent) Light() any {
	out := SnapshotEvent{Full: e.Full, Downloads: make([]Snapshot, len(e.Downloads))}
	for i, s := range e.Downloads {
		out.Downloads[i] = s.light()
	}
	return out
}

type Module struct {
	cfg    func() Config
	db     *store.DB // nil : rien n'est enregistré (tests)
	client *http.Client
	svc    *Service

	mu    sync.Mutex
	list  []*Download
	queue []*Download // file d'attente, dans l'ordre d'arrivée
	dirty bool
	emit  core.Emitter
	ctx   context.Context
	wg    sync.WaitGroup // téléchargements en cours
	bg    sync.WaitGroup // loop, saver, syncer, watcher

	saveReq chan struct{}
	saveMu  sync.Mutex          // protège aussi saved
	saved   map[string]savedRow // ce qui est en base (writeList)
	warn    string

	hot     atomic.Pointer[Config] // copie des réglages pour les chemins fréquents (Reconfigure)
	jr      *journal
	jrStop  chan struct{}
	jrDone  chan struct{}
	checkCh chan struct{}

	lim limiter // plafond de débit global (Config.LimitBps)

	toTorrent TorrentFunc // module torrent (SetTorrent) ; nil : pas de module torrent
}

// New : db = data.db (nil : rien n'est enregistré).
func New(db *store.DB, cfg func() Config) *Module {
	// HTTP/2 multiplexerait toutes les « connexions » sur un seul socket TCP :
	// on se limite à HTTP/1.1 pour avoir de vraies connexions parallèles.
	protos := new(http.Protocols)
	protos.SetHTTP1(true)
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ResponseHeaderTimeout: 20 * time.Second,
		MaxIdleConnsPerHost:   64,
		Protocols:             protos,
	}
	m := &Module{cfg: cfg, db: db, client: &http.Client{}, saveReq: make(chan struct{}, 1), jr: newJournal(db), saved: map[string]savedRow{},
		jrStop: make(chan struct{}), jrDone: make(chan struct{}), checkCh: make(chan struct{}, 1)}
	m.svc = &Service{m: m}
	m.client.Transport = uaTransport{base: tr, ua: func() string { return m.conf().UserAgent }}
	m.Reconfigure()
	return m
}

// uaTransport ajoute le User-Agent réglé à chaque requête (sonde, reprises, parties).
// Sans lui, Go envoie « Go-http-client/1.1 », que certains hébergeurs refusent (403).
type uaTransport struct {
	base http.RoundTripper
	ua   func() string
}

func (t uaTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if ua := t.ua(); ua != "" && r.Header.Get("User-Agent") == "" {
		r = r.Clone(r.Context())
		r.Header.Set("User-Agent", ua)
	}
	return t.base.RoundTrip(r)
}

// Reconfigure relit les réglages utilisés à chaud (tampon, écriture forcée, journal, vérification).
// Appelé à la création et après chaque changement de réglages.
func (m *Module) Reconfigure() {
	c := m.cfg()
	m.hot.Store(&c)
	m.lim.set(c.LimitBps)
	m.jr.configure(c.JournalOn, c.JournalLevel)
	select { // nouvel intervalle de vérification : on repart tout de suite
	case m.checkCh <- struct{}{}:
	default:
	}
}

func (m *Module) conf() *Config { return m.hot.Load() }

func (m *Module) Name() string    { return "downloader" }
func (m *Module) Bindings() []any { return []any{m.svc} }
func (m *Module) Events() map[string]any {
	return map[string]any{EventSnapshot: SnapshotEvent{}, EventLog: LogEvent{}, core.EventNotify: core.Note{}}
}

// CheckConfig crée les dossiers d'une nouvelle configuration ; une erreur refuse le changement de réglages.
func CheckConfig(c Config) error {
	for label, dir := range map[string]string{"dossier de destination": c.Dir, "dossier temporaire": c.TempDir} {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("%s %s : %w", label, dir, err)
		}
	}
	return nil
}

func (m *Module) Start(ctx context.Context, emit core.Emitter) error {
	m.ctx, m.emit = ctx, emit
	list, saved, err := loadList(m.db)
	if err != nil {
		// base abîmée : l'appli démarre quand même, et rien de ce qui est en base n'est effacé
		m.warn = fmt.Sprintf("Liste des téléchargements illisible dans data.db : %v", err)
	}
	for _, d := range list {
		d.client, d.mod = m.client, m
	}
	m.list, m.saved = list, saved
	m.dirty = true
	if m.db != nil && err == nil {
		// lignes du journal d'un téléchargement supprimé alors qu'un lot était en route
		if _, err := m.db.Exec("DELETE FROM download_log WHERE download_id NOT IN (SELECT id FROM downloads)"); err != nil {
			core.Log.Warnf("journal des téléchargements : %v", err)
		}
	}
	m.jr.emit = func(e LogEvent) { emit.Emit(EventLog, e) }
	go func() { m.jr.run(m.jrStop); close(m.jrDone) }()
	if m.warn != "" {
		core.Log.Warnf("%s", m.warn)
	}
	for _, f := range []func(context.Context){m.loop, m.saver, m.syncer, m.watcher} {
		m.bg.Add(1)
		go func() { defer m.bg.Done(); f(ctx) }()
	}
	if m.cfg().ResumeOnStart {
		// petit délai : au lancement avec Windows, le réseau n'est pas toujours prêt tout de suite
		time.AfterFunc(resumeDelay, m.resumeInterrupted)
	}
	return nil
}

// resumeInterrupted remet dans la file, dans l'ordre de la liste, ce que la dernière fermeture
// de l'appli a interrompu (téléchargements en cours ou en attente).
func (m *Module) resumeInterrupted() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx.Err() != nil {
		return
	}
	n := 0
	for _, d := range m.list {
		d.mu.Lock()
		ok := d.interrupted && !d.running && d.state == Paused
		d.mu.Unlock()
		if ok {
			m.enqueueLocked(d, "")
			n++
		}
	}
	if n > 0 {
		core.Log.Infof("reprise automatique de %d téléchargement(s) interrompu(s) par la fermeture", n)
		go m.requestSave()
	}
}

// Stop met tout en pause (les .part restent), attend la fin des goroutines et enregistre l'état final.
// Le contexte passé à Start doit déjà être annulé : les goroutines de fond s'arrêtent sur lui.
// Au retour, plus rien n'écrit dans le dossier (sauf délai ctx dépassé).
func (m *Module) Stop(ctx context.Context) error {
	m.mu.Lock()
	for _, d := range m.list {
		d.mu.Lock()
		if d.running || d.state == Queued {
			d.interrupted = true // repris au prochain démarrage si Réglages → Système le demande
		}
		if d.cancel != nil {
			d.cancel()
		}
		if d.state == Queued {
			d.state = Paused
		}
		d.mu.Unlock()
	}
	m.queue = nil
	m.mu.Unlock()
	done := make(chan struct{})
	// saver compris : sans cela, il pourrait réécrire le fichier d'état après l'enregistrement final
	go func() { m.wg.Wait(); m.bg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	err := m.persist()
	close(m.jrStop) // vide la file du journal
	select {
	case <-m.jrDone:
	case <-ctx.Done():
	}
	return err
}

// ---------- file d'attente ----------

// scheduleLocked lance les téléchargements en attente tant qu'il reste de la place. Sous m.mu.
func (m *Module) scheduleLocked() {
	limit := max(1, m.cfg().MaxActive)
	running := 0
	for _, d := range m.list {
		d.mu.Lock()
		if d.running {
			running++
		}
		d.mu.Unlock()
	}
	for len(m.queue) > 0 && running < limit && m.ctx.Err() == nil {
		d := m.queue[0]
		m.queue = m.queue[1:]
		m.launchLocked(d)
		running++
	}
	m.dirty = true
}

func (m *Module) launchLocked(d *Download) {
	ctx, cancel := context.WithCancel(m.ctx)
	done := make(chan struct{})
	d.mu.Lock()
	newURL := d.pendingURL
	d.pendingURL = ""
	d.running, d.cancel, d.doneCh, d.interrupted = true, cancel, done, false
	d.started, d.err, d.kind, d.missing = time.Now(), "", "", false
	d.buf = defaultBuf
	if c := m.conf(); c != nil && c.BufferSize > 0 {
		d.buf = c.BufferSize
	}
	if d.size == 0 {
		d.state = Probing
	} else {
		d.state = Checking
	}
	d.mu.Unlock()
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer close(done)
		d.run(ctx, m.ctx, newURL)
		cancel()
		m.mu.Lock()
		m.scheduleLocked()
		idle := len(m.queue) == 0 && !m.anyRunningLocked()
		m.mu.Unlock()
		m.requestSave()
		if idle && d.snapshot(0).State == Done && m.ctx.Err() == nil {
			m.notify("queueDone", "", "Tous les téléchargements sont terminés", "")
		}
	}()
}

func (m *Module) enqueueLocked(d *Download, newURL string) {
	d.mu.Lock()
	d.state, d.pendingURL, d.notice = Queued, newURL, ""
	d.mu.Unlock()
	m.queue = append(m.queue, d)
	m.scheduleLocked()
}

// Reschedule : appelé quand le nombre de téléchargements simultanés change.
func (m *Module) Reschedule() {
	m.mu.Lock()
	m.scheduleLocked()
	m.mu.Unlock()
}

// ---------- boucles ----------

// loop publie les instantanés : en continu tant qu'un téléchargement est actif,
// puis une dernière fois après un changement (fin, suppression…).
func (m *Module) loop(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	last, lastFull := time.Now(), time.Time{}
	prev := map[string]bool{} // actifs au tick précédent : leur fin doit partir une dernière fois
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			dt := now.Sub(last).Seconds()
			last = now
			m.mu.Lock()
			list := slices.Clone(m.list)
			dirty := m.dirty
			m.dirty = false
			m.mu.Unlock()
			cur := make(map[string]bool, len(prev))
			for _, d := range list {
				if d.isActive() {
					cur[d.ID] = true
				}
			}
			if !dirty && len(cur) == 0 && len(prev) == 0 {
				continue // rien n'a changé
			}
			// liste complète : après un changement de la liste ou d'un téléchargement inactif,
			// et toutes les fullEvery ; sinon, seulement ce qui bouge (l'historique ne pèse rien)
			full := dirty || now.Sub(lastFull) >= fullEvery
			snaps := make([]Snapshot, 0, len(cur)+len(prev))
			for _, d := range list {
				if full || cur[d.ID] || prev[d.ID] {
					snaps = append(snaps, d.snapshot(dt))
				}
			}
			if full {
				lastFull = now
			}
			m.emit.Emit(EventSnapshot, SnapshotEvent{Full: full, Downloads: snaps})
			prev = cur
		}
	}
}

// saver enregistre la liste : sur demande (changement d'état, écriture forcée sur le disque)
// et toutes les 30 s pendant un téléchargement (durées).

// syncer force l'écriture sur le disque des téléchargements en cours selon les réglages
// (volume ou délai), puis fait enregistrer les nouvelles positions sûres. Une goroutine à part :
// un Sync lent (disque dur, clé USB) ne retarde ni les instantanés ni les autres téléchargements.
func (m *Module) syncer(ctx context.Context) {
	t := time.NewTicker(syncTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c := m.conf()
			m.mu.Lock()
			list := slices.Clone(m.list)
			m.mu.Unlock()
			synced := false
			for _, d := range list {
				if d.syncIfDue(c.SyncBytes, c.SyncDelay) {
					synced = true
				}
			}
			if synced {
				m.requestSave()
			}
		}
	}
}
func (m *Module) saver(ctx context.Context) {
	t := time.NewTicker(saveEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.saveReq:
			m.persist()
		case <-t.C:
			if m.anyRunning() {
				m.persist()
			}
		}
	}
}

func (m *Module) requestSave() {
	select {
	case m.saveReq <- struct{}{}:
	default:
	}
}

func (m *Module) persist() error {
	if m.db == nil {
		return nil
	}
	m.saveMu.Lock()
	defer m.saveMu.Unlock()
	m.mu.Lock()
	list := slices.Clone(m.list)
	m.mu.Unlock()
	recs := make([]record, 0, len(list))
	for _, d := range list {
		recs = append(recs, d.record()) // positions sûres (voir record)
	}
	err := writeList(m.db, m.saved, recs)
	if err != nil {
		core.Log.Errorf("téléchargements : %v", err)
	}
	return err
}

// LoadImported ajoute à la liste les téléchargements que l'import des anciennes données (legacy.go)
// vient d'écrire en base, à la suite de ceux qui y sont déjà, puis relance ce que la fermeture
// avait interrompu si Réglages → Système le demande.
func (m *Module) LoadImported() {
	if m.db == nil {
		return
	}
	recs, err := readRecords(m.db)
	if err != nil {
		core.Log.Errorf("téléchargements importés : %v", err)
		return
	}
	m.mu.Lock()
	have := make(map[string]bool, len(m.list))
	for _, d := range m.list {
		have[d.ID] = true
	}
	var added []*Download
	for _, r := range recs {
		if !have[r.ID] {
			d := fromRecord(r)
			d.client, d.mod = m.client, m
			added = append(added, d)
		}
	}
	m.list = append(m.list, added...)
	m.dirty = true
	m.mu.Unlock()
	if len(added) == 0 {
		return
	}
	m.saveMu.Lock()
	for _, d := range added {
		r := d.record()
		m.saved[d.ID], _ = rowOf(-1, r) // pos -1 : réécrit à sa place au prochain enregistrement
	}
	m.saveMu.Unlock()
	m.requestSave()
	if m.cfg().ResumeOnStart {
		m.resumeInterrupted()
	}
}

func (m *Module) anyRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.anyRunningLocked()
}

func (m *Module) anyRunningLocked() bool {
	for _, d := range m.list {
		d.mu.Lock()
		r := d.running
		d.mu.Unlock()
		if r {
			return true
		}
	}
	return false
}

func (m *Module) markDirty() {
	m.mu.Lock()
	m.dirty = true
	m.mu.Unlock()
}

// ---------- actions ----------

var (
	errNotFound = errors.New("téléchargement inconnu")
	errConflict = errors.New("action impossible dans l'état actuel")
)

func (m *Module) find(id string) (*Download, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.list {
		if d.ID == id {
			return d, nil
		}
	}
	return nil, fmt.Errorf("%w : %s", errNotFound, id)
}

func checkURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("adresse invalide : http:// ou https:// attendu")
	}
	return u.String(), nil
}

type StartRequest struct {
	URL         string `json:"url" doc:"Lien http(s) du fichier, ou lien magnet (envoyé au module torrent : état sent)"`
	Connections int    `json:"connections,omitempty" minimum:"0" maximum:"32" doc:"0 ou absent : valeur des réglages"`
	Parts       int    `json:"parts,omitempty" minimum:"0" maximum:"256" doc:"0 ou absent : valeur des réglages"`
	IfExists    string `json:"ifExists,omitempty" enum:"rename,replace" doc:"Si le fichier existe déjà. Absent : s'arrêter dans l'état exists et attendre une décision (/resolve). rename : télécharger sous « nom (2) ». replace : remplacer le fichier à la fin"`
	LimitMBps   int    `json:"limitMBps,omitempty" minimum:"0" maximum:"10000" doc:"Plafond propre à ce téléchargement, en Mo/s. 0 ou absent : seulement le plafond global"`
}

type BatchRequest struct {
	URLs        []string `json:"urls" minItems:"1" maxItems:"1000" doc:"Liens http(s) ou magnet, lancés dans cet ordre"`
	Connections int      `json:"connections,omitempty" minimum:"0" maximum:"32" doc:"Pour chaque lien. 0 ou absent : valeur des réglages"`
	Parts       int      `json:"parts,omitempty" minimum:"0" maximum:"256" doc:"Pour chaque lien. 0 ou absent : valeur des réglages"`
	IfExists    string   `json:"ifExists,omitempty" enum:"rename,replace" doc:"Pour chaque lien, si le fichier existe déjà (voir POST /api/downloads)"`
	LimitMBps   int      `json:"limitMBps,omitempty" minimum:"0" maximum:"10000" doc:"Plafond propre à chaque téléchargement du lot, en Mo/s. 0 ou absent : seulement le plafond global"`
}

func (m *Module) start(req StartRequest) (string, error) {
	ids, err := m.startMany([]string{req.URL}, req.Connections, req.Parts, req.IfExists, req.LimitMBps)
	if err != nil {
		return "", err
	}
	return ids[0], nil
}

// startMany valide tous les liens d'abord : un seul lien invalide et rien n'est lancé.
// Les téléchargements entrent ensuite dans la file dans l'ordre donné.
func (m *Module) startMany(urls []string, nconn, nparts int, ifExists string, limitMBps int) ([]string, error) {
	if m.ctx == nil {
		return nil, errors.New("module non démarré")
	}
	if ifExists != IfExistsAsk && ifExists != IfExistsRename && ifExists != IfExistsReplace {
		return nil, fmt.Errorf("ifExists : rename, replace ou absent (%q)", ifExists)
	}
	if len(urls) == 0 {
		return nil, errors.New("aucun lien")
	}
	clean := make([]string, len(urls))
	var bad []string
	for i, raw := range urls {
		u, err := m.checkLink(raw)
		if err != nil {
			bad = append(bad, fmt.Sprintf("lien %d : %v", i+1, err))
		}
		clean[i] = u
	}
	if len(bad) > 0 {
		return nil, errors.New(strings.Join(bad, " ; ") + " (aucun téléchargement lancé)")
	}
	cfg := m.cfg()
	if nconn <= 0 {
		nconn = cfg.Connections
	}
	if nparts <= 0 {
		nparts = cfg.Parts
	}
	if nconn > 32 || nparts > 256 {
		return nil, errors.New("connexions : 32 au plus ; parties : 256 au plus")
	}
	if limitMBps < 0 || limitMBps > maxLimitMBps {
		return nil, fmt.Errorf("plafond : entre 0 et %d Mo/s", maxLimitMBps)
	}
	ids := make([]string, len(clean))
	var magnets []*Download // envoyés au module torrent, hors verrou
	m.mu.Lock()
	for i, u := range clean {
		id := make([]byte, 6)
		rand.Read(id)
		d := &Download{ID: hex.EncodeToString(id), url: u, client: m.client, dir: cfg.Dir, tempDir: cfg.TempDir,
			nconn: nconn, nparts: nparts, ifExists: ifExists, created: time.Now(), mod: m, limitMBps: limitMBps}
		d.lim.set(int64(limitMBps) * 1e6)
		m.list = append(m.list, d)
		if isMagnet(u) {
			d.name, d.state = magnetName(u), Probing
			magnets = append(magnets, d)
		} else {
			m.enqueueLocked(d, "")
		}
		ids[i] = d.ID
	}
	m.mu.Unlock()
	for _, d := range magnets {
		m.sendMagnet(d)
	}
	m.requestSave()
	return ids, nil
}

// pause : un téléchargement en cours s'arrête (le .part reste), un téléchargement en attente sort de la file.
func (m *Module) pause(id string) error {
	d, err := m.find(id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.interrupted = false // pause voulue : pas de reprise automatique au démarrage
	switch {
	case d.running:
		d.cancel()
	case d.state == Queued:
		m.queue = slices.DeleteFunc(m.queue, func(x *Download) bool { return x == d })
		d.state = Paused
		m.dirty = true
	default:
		return fmt.Errorf("%w : %s n'est pas en cours", errConflict, d.ID)
	}
	return nil
}

// resume relance un téléchargement en pause ou en échec, éventuellement avec un nouveau lien.
func (m *Module) resume(id, newURL string) error {
	d, err := m.find(id)
	if err != nil {
		return err
	}
	if newURL != "" {
		if newURL, err = checkURL(newURL); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d.mu.Lock()
	st, running := d.state, d.running
	d.mu.Unlock()
	if running || st == Queued || st == Done || st == Sent || st == TorrentAsk {
		return fmt.Errorf("%w : %s est %s", errConflict, d.ID, st)
	}
	m.enqueueLocked(d, newURL)
	go m.requestSave()
	return nil
}

const maxLimitMBps = 10000

// setLimit change le plafond propre à un téléchargement (Mo/s, 0 = aucun), à chaud.
func (m *Module) setLimit(id string, mbps int) error {
	if mbps < 0 || mbps > maxLimitMBps {
		return fmt.Errorf("plafond : entre 0 et %d Mo/s", maxLimitMBps)
	}
	d, err := m.find(id)
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.limitMBps = mbps
	d.mu.Unlock()
	d.lim.set(int64(mbps) * 1e6)
	if mbps > 0 {
		d.logf(lvInfo, 0, "Plafond de débit : %d Mo/s", mbps)
	} else {
		d.logf(lvInfo, 0, "Plafond de débit retiré")
	}
	m.markDirty()
	m.requestSave()
	return nil
}

// pauseAll met en pause tout ce qui tourne ou attend. Renvoie le nombre de téléchargements touchés.
func (m *Module) pauseAll() int {
	m.mu.Lock()
	list := slices.Clone(m.list)
	m.mu.Unlock()
	n := 0
	for _, d := range list {
		if m.pause(d.ID) == nil {
			n++
		}
	}
	return n
}

// resumeAll relance, dans l'ordre de la liste, tout ce qui est en pause (pas les échecs ni les
// fichiers déjà présents, qui attendent une décision). Renvoie le nombre de téléchargements relancés.
func (m *Module) resumeAll() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, d := range m.list {
		d.mu.Lock()
		ok := d.state == Paused && !d.running
		d.mu.Unlock()
		if ok {
			m.enqueueLocked(d, "")
			n++
		}
	}
	if n > 0 {
		go m.requestSave()
	}
	return n
}

// Busy : un téléchargement tourne (transfert, vérification, copie). Sert à empêcher la mise en veille.
func (m *Module) Busy() bool { return m.anyRunning() }

// PauseAll / ResumeAll : menu de l'icône de la zone de notification.
func (m *Module) PauseAll() int  { return m.pauseAll() }
func (m *Module) ResumeAll() int { return m.resumeAll() }

// resolve répond à l'état « exists » : rename (télécharger sous un nom numéroté) ou replace.
// resolve : décision pour un téléchargement en attente. État exists : rename ou replace. État
// torrent (fichier .torrent) : torrent (l'envoyer au module torrent) ou download (le télécharger).
func (m *Module) resolve(id, action string) error {
	want := Exists
	switch action {
	case IfExistsRename, IfExistsReplace:
	case "torrent", "download":
		want = TorrentAsk
	default:
		return fmt.Errorf("action : rename, replace, torrent ou download (%q)", action)
	}
	d, err := m.find(id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d.mu.Lock()
	if d.state != want {
		st := d.state
		d.mu.Unlock()
		return fmt.Errorf("%w : %s est %s, pas en attente de cette décision", errConflict, d.ID, st)
	}
	switch action {
	case "torrent":
		d.torrent, d.notice = "send", ""
	case "download":
		d.torrent, d.notice = "download", ""
	default:
		d.ifExists, d.notice, d.name, d.path = action, "", "", ""
	}
	d.mu.Unlock()
	m.enqueueLocked(d, "")
	go m.requestSave()
	return nil
}

// fileExists dit s'il y a encore un fichier à supprimer pour ce téléchargement :
// le fichier final s'il est terminé, sinon le fichier partiel.
func (m *Module) fileExists(id string) (bool, error) {
	d, err := m.find(id)
	if err != nil {
		return false, err
	}
	d.mu.Lock()
	target := d.part
	switch d.state {
	case Done:
		target = d.path
	case Exists:
		target = "" // d.path désigne le fichier d'un autre téléchargement : jamais proposé à la suppression
	}
	d.mu.Unlock()
	if target == "" {
		return false, nil
	}
	_, err = os.Stat(target)
	return err == nil, nil
}

// remove retire le téléchargement de la liste ; deleteFile supprime aussi le fichier
// (le fichier final s'il est terminé, sinon le fichier partiel).
func (m *Module) remove(id string, deleteFile bool) error {
	d, err := m.find(id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.queue = slices.DeleteFunc(m.queue, func(x *Download) bool { return x == d })
	m.mu.Unlock()
	d.mu.Lock()
	running, done := d.running, d.doneCh
	if running {
		d.cancel()
	}
	d.mu.Unlock()
	if running { // attendre la fermeture du fichier : Windows refuse de supprimer un fichier ouvert
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			return errors.New("le téléchargement ne s'arrête pas, réessaie dans un instant")
		}
	}
	if deleteFile {
		d.mu.Lock()
		target := d.part
		switch d.state {
		case Done:
			target = d.path
		case Exists:
			target = ""
		}
		d.mu.Unlock()
		if target != "" {
			if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("suppression de %s : %w", target, err)
			}
		}
	}
	m.mu.Lock()
	m.list = slices.DeleteFunc(m.list, func(x *Download) bool { return x == d })
	m.dirty = true
	m.mu.Unlock()
	m.jr.remove(d.ID)
	m.requestSave()
	return nil
}

// Activity : téléchargements en cours (états actifs) : nombre, octets reçus et taille totale
// (0 si inconnue), débit des téléchargements en phase de téléchargement. Pour l'info-bulle de
// l'icône ; seuls les actifs sont figés, l'historique ne coûte rien.
func (m *Module) Activity() (count int, received, size int64, speed float64) {
	m.mu.Lock()
	list := slices.Clone(m.list)
	m.mu.Unlock()
	for _, d := range list {
		if !d.isActive() {
			continue
		}
		s := d.snapshot(0)
		count++
		received += s.Received
		size += s.Size
		if s.State == Downloading {
			speed += s.Speed
		}
	}
	return
}

func (m *Module) snapshots() []Snapshot {
	m.mu.Lock()
	list := slices.Clone(m.list)
	m.mu.Unlock()
	out := make([]Snapshot, 0, len(list))
	for _, d := range list {
		out = append(out, d.snapshot(0))
	}
	return out
}

// ---------- API HTTP (documentée automatiquement dans /docs) ----------

func httpErr(err error) error {
	switch {
	case errors.Is(err, errNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, errConflict):
		return huma.Error409Conflict(err.Error())
	}
	return huma.Error400BadRequest(err.Error())
}

// idPath : entrée des routes /api/downloads/{id}/… sans corps. Ne pas l'intégrer (embed) dans
// une autre structure d'entrée : huma ignore un champ intégré non exporté, l'id arrive vide.
type idPath struct {
	ID string `path:"id" doc:"Identifiant du téléchargement"`
}

// markMissing : un fichier constaté absent lors d'une action (Ouvrir, Afficher).
func (m *Module) markMissing(d *Download, final bool) {
	d.mu.Lock()
	ok := !d.running && (final || d.state != Done)
	if ok {
		d.missing = true
	}
	d.mu.Unlock()
	if ok {
		m.markDirty()
	}
}

func (m *Module) Routes(h core.HTTP) {
	api, tags := h.API, []string{"Téléchargements"}
	op := func(id, method, path, sum, desc string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: sum, Description: desc, Tags: tags, DefaultStatus: status}
	}

	type listIn struct {
		Active bool `query:"active" doc:"Seulement les téléchargements actifs (préparation, téléchargement, vérification, déplacement)"`
		Light  bool `query:"light" doc:"Sans connexions ni plages (conns, segments) : bien plus léger avec un long historique"`
	}
	type listOut struct{ Body []Snapshot }
	huma.Register(api, op("list-downloads", http.MethodGet, "/api/downloads", "Lister les téléchargements", "", 0),
		func(_ context.Context, in *listIn) (*listOut, error) {
			all := m.snapshots()
			out := all[:0]
			for _, s := range all {
				if in.Active && !s.State.active() {
					continue
				}
				if in.Light {
					s = s.light()
				}
				out = append(out, s)
			}
			return &listOut{Body: out}, nil
		})

	type oneOut struct{ Body Snapshot }
	type logOut struct{ Body []Entry }
	huma.Register(api, op("get-download-log", http.MethodGet, "/api/downloads/{id}/log", "Journal d'un téléchargement",
		"Les dernières lignes (1000 au plus). Les nouvelles arrivent en direct par l'événement downloader:log.", 0),
		func(_ context.Context, in *idPath) (*logOut, error) {
			if _, err := m.find(in.ID); err != nil {
				return nil, httpErr(err)
			}
			return &logOut{Body: m.jr.read(in.ID, journalRead)}, nil
		})

	huma.Register(api, op("get-download", http.MethodGet, "/api/downloads/{id}", "Lire un téléchargement", "", 0),
		func(_ context.Context, in *idPath) (*oneOut, error) {
			d, err := m.find(in.ID)
			if err != nil {
				return nil, httpErr(err)
			}
			return &oneOut{Body: d.snapshot(0)}, nil
		})

	type startIn struct{ Body StartRequest }
	type startOut struct {
		Body struct {
			ID string `json:"id"`
		}
	}
	huma.Register(api, op("start-download", http.MethodPost, "/api/downloads", "Lancer un téléchargement",
		"Le téléchargement démarre tout de suite, ou attend dans la file si le nombre de téléchargements simultanés est atteint.", http.StatusAccepted),
		func(_ context.Context, in *startIn) (*startOut, error) {
			id, err := m.start(in.Body)
			if err != nil {
				return nil, httpErr(err)
			}
			o := &startOut{}
			o.Body.ID = id
			return o, nil
		})

	type batchIn struct{ Body BatchRequest }
	type batchOut struct {
		Body struct {
			IDs []string `json:"ids" doc:"Identifiants, dans l'ordre des liens envoyés"`
		}
	}
	huma.Register(api, op("start-downloads", http.MethodPost, "/api/downloads/batch", "Lancer une liste de téléchargements",
		"Tous les liens sont vérifiés avant de lancer quoi que ce soit : si l'un est invalide, la requête est refusée (400) et rien n'est lancé. "+
			"Les téléchargements entrent ensuite dans la file dans l'ordre donné, en respectant le nombre de téléchargements simultanés.", http.StatusAccepted),
		func(_ context.Context, in *batchIn) (*batchOut, error) {
			ids, err := m.startMany(in.Body.URLs, in.Body.Connections, in.Body.Parts, in.Body.IfExists, in.Body.LimitMBps)
			if err != nil {
				return nil, httpErr(err)
			}
			o := &batchOut{}
			o.Body.IDs = ids
			return o, nil
		})

	type resolveIn struct {
		ID   string `path:"id" doc:"Identifiant du téléchargement"`
		Body struct {
			Action string `json:"action" enum:"rename,replace,torrent,download" doc:"État exists — rename : télécharger sous « nom (2) » ; replace : remplacer le fichier existant à la fin. État torrent — torrent : envoyer le fichier .torrent au module torrent ; download : le télécharger comme un autre fichier"`
		}
	}
	huma.Register(api, op("resolve-download", http.MethodPost, "/api/downloads/{id}/resolve", "Décider pour un téléchargement en attente",
		"Pour un téléchargement dans l'état exists (fichier déjà présent) ou torrent (fichier .torrent). Pour annuler, le retirer de la liste (DELETE).", http.StatusAccepted),
		func(_ context.Context, in *resolveIn) (*struct{}, error) {
			return nil, httpErr2(m.resolve(in.ID, in.Body.Action))
		})

	huma.Register(api, op("pause-download", http.MethodPost, "/api/downloads/{id}/pause", "Mettre en pause",
		"Le fichier partiel est conservé ; un téléchargement en attente sort de la file.", http.StatusNoContent),
		func(_ context.Context, in *idPath) (*struct{}, error) { return nil, httpErr2(m.pause(in.ID)) })

	type resumeIn struct {
		ID   string `path:"id"`
		Body *struct {
			URL string `json:"url,omitempty" doc:"Nouveau lien, si l'ancien est mort. Il doit mener au même fichier (même taille, même contenu)."`
		}
	}
	huma.Register(api, op("resume-download", http.MethodPost, "/api/downloads/{id}/resume", "Reprendre",
		"Vérifie le lien (statut, page HTML, taille, ETag) et le raccord des données déjà reçues avant de continuer.", http.StatusAccepted),
		func(_ context.Context, in *resumeIn) (*struct{}, error) {
			u := ""
			if in.Body != nil {
				u = in.Body.URL
			}
			return nil, httpErr2(m.resume(in.ID, u))
		})

	type limitIn struct {
		ID   string `path:"id" doc:"Identifiant du téléchargement"`
		Body struct {
			LimitMBps int `json:"limitMBps" minimum:"0" maximum:"10000" doc:"Mo/s ; 0 : retire le plafond propre (le plafond global reste)"`
		}
	}
	huma.Register(api, op("limit-download", http.MethodPut, "/api/downloads/{id}/limit", "Plafond de débit d'un téléchargement",
		"S'applique tout de suite, en plus du plafond global des réglages. Conservé après une fermeture.", http.StatusNoContent),
		func(_ context.Context, in *limitIn) (*struct{}, error) {
			return nil, httpErr2(m.setLimit(in.ID, in.Body.LimitMBps))
		})

	type countOut struct {
		Body struct {
			Count int `json:"count" doc:"Nombre de téléchargements concernés"`
		}
	}
	huma.Register(api, op("pause-all", http.MethodPost, "/api/downloads/pause-all", "Tout mettre en pause",
		"Téléchargements en cours et en attente. Ils ne seront pas repris automatiquement au prochain démarrage.", 0),
		func(context.Context, *struct{}) (*countOut, error) {
			o := &countOut{}
			o.Body.Count = m.pauseAll()
			return o, nil
		})
	huma.Register(api, op("resume-all", http.MethodPost, "/api/downloads/resume-all", "Tout reprendre",
		"Remet dans la file, dans l'ordre de la liste, tous les téléchargements en pause (pas les échecs ni les fichiers déjà présents).", 0),
		func(context.Context, *struct{}) (*countOut, error) {
			o := &countOut{}
			o.Body.Count = m.resumeAll()
			return o, nil
		})

	type removeIn struct {
		ID         string `path:"id"`
		DeleteFile bool   `query:"deleteFile" doc:"Supprime aussi le fichier (final si terminé, partiel sinon)"`
	}
	huma.Register(api, op("delete-download", http.MethodDelete, "/api/downloads/{id}", "Retirer de la liste", "", http.StatusNoContent),
		func(_ context.Context, in *removeIn) (*struct{}, error) {
			return nil, httpErr2(m.remove(in.ID, in.DeleteFile))
		})

	h.Mux.HandleFunc("GET /dev/testfile", func(w http.ResponseWriter, r *http.Request) {
		if !m.cfg().DevTestFile {
			http.NotFound(w, r)
			return
		}
		testFile(w, r)
	})
}

func httpErr2(err error) error {
	if err == nil {
		return nil
	}
	return httpErr(err)
}

// ---------- méthodes exposées au JS : window.go.downloader.Service.* ----------

type Service struct{ m *Module }

func (s *Service) Start(req StartRequest) (string, error) { return s.m.start(req) }
func (s *Service) StartMany(req BatchRequest) ([]string, error) {
	return s.m.startMany(req.URLs, req.Connections, req.Parts, req.IfExists, req.LimitMBps)
}
func (s *Service) Resolve(id, action string) error         { return s.m.resolve(id, action) }
func (s *Service) FileExists(id string) (bool, error)      { return s.m.fileExists(id) }
func (s *Service) Pause(id string) error                   { return s.m.pause(id) }
func (s *Service) SetLimit(id string, mbps int) error      { return s.m.setLimit(id, mbps) }
func (s *Service) Resume(id, newURL string) error          { return s.m.resume(id, newURL) }
func (s *Service) Remove(id string, deleteFile bool) error { return s.m.remove(id, deleteFile) }
func (s *Service) List() []Snapshot                        { return s.m.snapshots() }
func (s *Service) Warning() string {
	return strings.Join(slices.DeleteFunc([]string{s.m.warn, s.m.db.Warning()}, func(w string) bool { return w == "" }), "\n")
}

// Reveal ouvre l'explorateur sur le fichier final (terminé), le fichier existant (déjà présent)
// ou le fichier partiel. Fichier introuvable : erreur explicite, au lieu d'ouvrir un dossier quelconque.
func (s *Service) Reveal(id string) error {
	d, err := s.m.find(id)
	if err != nil {
		return err
	}
	snap := d.snapshot(0)
	target := snap.Part
	if snap.State == Done || snap.State == Exists {
		target = snap.Path
	}
	if target == "" {
		return errors.New("aucun fichier sur le disque pour l'instant : le téléchargement n'a pas commencé")
	}
	if _, err := os.Stat(target); err != nil {
		s.m.markMissing(d, snap.State == Done)
		return fmt.Errorf("le fichier n'existe plus : %s", target)
	}
	return shell.Reveal(target)
}

// Open ouvre le fichier terminé avec l'application associée.
func (s *Service) Open(id string) error {
	d, err := s.m.find(id)
	if err != nil {
		return err
	}
	snap := d.snapshot(0)
	if snap.State != Done {
		return errors.New("le fichier n'est pas encore terminé")
	}
	if _, err := os.Stat(snap.Path); err != nil {
		s.m.markMissing(d, true)
		return fmt.Errorf("le fichier n'existe plus : %s", snap.Path)
	}
	return shell.Open(snap.Path)
}

// Log : les dernières lignes du journal du téléchargement.
func (s *Service) Log(id string) []Entry { return s.m.jr.read(id, journalRead) }
