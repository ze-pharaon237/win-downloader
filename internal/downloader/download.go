package downloader

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultBuf = 1 << 20                // tampon par connexion si aucun réglage (tests)
	flushEvery = 250 * time.Millisecond // un tampon pas plein est quand même écrit après ce délai
	minPart    = 1 << 20                // une partie initiale fait au moins 1 Mio
	minSplit   = 4 << 20                // une partie n'est coupée en deux que s'il lui reste au moins 4 Mio
	splitAlign = 64 << 10               // les coupes tombent sur des multiples de 64 Kio
	maxRetries = 8                      // tentatives successives par connexion avant d'abandonner
	idleLimit  = 20 * time.Second       // une connexion qui ne reçoit plus rien est relancée
	seamWindow = 64 << 10               // reprise : octets comparés avec le serveur juste avant chaque point d'arrêt
	seamRewind = 4 << 20                // reprise : recul en cas de raccord douteux
)

type State string

const (
	Probing     State = "probing"     // interrogation du serveur (taille, nom, plages)
	Checking    State = "checking"    // reprise : contrôle du lien et du raccord avant de continuer
	Downloading State = "downloading" //
	Verifying   State = "verifying"   // calcul de l'empreinte SHA-256
	Moving      State = "moving"      // copie du .part vers la destination (dossier temporaire sur un autre disque)
	Done        State = "done"        //
	Failed      State = "error"       // voir ErrKind
	Paused      State = "paused"      // en pause ou interrompu : reprenable
	Queued      State = "queued"      // attend une place (Réglages → téléchargements simultanés)
	Exists      State = "exists"      // un fichier du même nom existe déjà : attend la décision (voir IfExists)
	TorrentAsk  State = "torrent"     // fichier .torrent : attend la décision (module torrent ou téléchargement normal)
	Sent        State = "sent"        // envoyé au module torrent (lien magnet ou fichier .torrent) : terminé ici
)

// IfExists : que faire si le fichier final existe déjà dans le dossier de destination.
const (
	IfExistsAsk     = ""        // s'arrêter dans l'état « exists » et laisser l'utilisateur choisir
	IfExistsRename  = "rename"  // télécharger quand même, sous « nom (2).ext »
	IfExistsReplace = "replace" // télécharger et remplacer le fichier existant à la fin
)

var (
	errExists     = errors.New("un fichier du même nom existe déjà")
	errTorrentAsk = errors.New("fichier torrent : en attente de décision")
	errSent       = errors.New("envoyé au module torrent")
)

func (s State) active() bool {
	return s == Probing || s == Checking || s == Downloading || s == Verifying || s == Moving
}

// ErrKind dit à l'interface quoi proposer après un échec.
type ErrKind string

const (
	KindLink    ErrKind = "link"    // lien mort, expiré, page HTML, fichier distant changé → proposer un nouveau lien
	KindNetwork ErrKind = "network" // serveur injoignable, coupures répétées → réessayer
	KindDisk    ErrKind = "disk"    // écriture locale impossible → vérifier le dossier / l'espace libre
)

type failure struct {
	kind ErrKind
	msg  string
}

func (f *failure) Error() string { return f.msg }

func fail(kind ErrKind, format string, a ...any) error {
	return &failure{kind: kind, msg: fmt.Sprintf(format, a...)}
}

func kindOf(err error) ErrKind {
	var f *failure
	if errors.As(err, &f) {
		return f.kind
	}
	return KindNetwork
}

// segment : partie [start, end) du fichier. conn = connexion qui la télécharge (-1 : libre).
// end peut diminuer quand une autre connexion en prend la seconde moitié (vol de travail).
type segment struct {
	start, end int64
	pos        atomic.Int64
	conn       int
	done       bool
}

type conn struct {
	id       int
	state    string // connecting | active | retry | idle
	seg      *segment
	retryAt  time.Time
	attempts int
	bytes    atomic.Int64
	last     int64
	speed    float64
}

type Download struct {
	ID     string
	client *http.Client

	mu         sync.Mutex
	url        string
	dir        string // dossier de destination choisi au lancement
	tempDir    string // dossier des .part ("" = à côté du fichier final)
	nconn      int
	nparts     int
	name       string
	path       string // fichier final
	part       string // fichier partiel
	size       int64
	ranges     bool
	etag       string
	lastMod    string
	ctype      string
	state      State
	err        string
	kind       ErrKind
	notice     string
	segs       []*segment
	conns      []*conn
	splits     int
	drops      int
	elapsed    float64 // secondes cumulées des sessions précédentes
	started    time.Time
	created    time.Time
	finished   time.Time
	sha        string
	file       *os.File
	verified   atomic.Int64
	running    bool
	pendingURL string  // nouveau lien à utiliser au prochain lancement (file d'attente)
	ifExists   string  // IfExists*
	torrent    string  // fichier .torrent : "" = selon Config.TorrentLinks, "send" ou "download" (décision prise)
	torrentID  string  // empreinte du torrent une fois envoyé au module torrent (état sent)
	mod        *Module // module propriétaire (journal, notifications, réglages à chaud)
	buf        int     // taille du tampon par connexion pour cette session
	missing    bool    // le fichier (final, ou partiel en pause) n'existe plus sur le disque

	// interrupted : en cours ou en attente quand l'appli s'est fermée (repris au démarrage si
	// Réglages → Système le demande). Remis à zéro par un lancement ou une pause de l'utilisateur.
	interrupted bool
	limitMBps   int     // plafond propre à ce téléchargement (Mo/s, 0 = aucun) ; le plafond global s'applique en plus
	lim         limiter // seau à jetons de ce plafond

	// Écriture forcée sur le disque (Sync) : le fichier d'état n'enregistre que des positions
	// dont les données sont garanties sur le disque.
	unsynced atomic.Int64 // octets écrits depuis la dernière synchronisation
	lastSync time.Time
	synced   []segRecord // positions au moment de la dernière synchronisation
	cancel   context.CancelFunc
	doneCh   chan struct{}
}

// run enchaîne les étapes. ctx : ce téléchargement (pause) ; app : l'application (fermeture).
func (d *Download) run(ctx, app context.Context, newURL string) {
	d.mu.Lock()
	fresh := d.size == 0
	d.mu.Unlock()
	var err error
	if fresh {
		err = d.probe(ctx, newURL)
	} else {
		err = d.prepareResume(ctx, newURL)
	}
	if err == nil {
		d.mu.Lock()
		d.synced, d.lastSync = d.segRecordsLocked(), time.Now() // rien d'écrit depuis : positions sûres
		d.unsynced.Store(0)
		d.mu.Unlock()
		d.logf(lvInfo, 0, "Transfert : %d connexion(s), %d partie(s), tampon de %s par connexion", len(d.conns), len(d.segs), fmtBytes(int64(d.buf)))
		err = d.transfer(ctx)
	}
	if err == nil {
		err = d.hash(ctx)
	}
	if err == nil {
		err = d.finalize(ctx)
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if d.file != nil {
		d.file.Sync()
		d.file.Close()
		d.file = nil
	}
	d.elapsed += time.Since(d.started).Seconds()
	d.started = time.Time{}
	d.running = false
	for _, c := range d.conns {
		c.state, c.speed = "idle", 0
	}
	d.synced = nil
	switch {
	case err == nil:
		d.state, d.finished = Done, time.Now()
	case errors.Is(err, errExists):
		d.state = Exists
	case errors.Is(err, errTorrentAsk):
		d.state = TorrentAsk
	case errors.Is(err, errSent):
		d.state, d.finished = Sent, time.Now()
	case ctx.Err() != nil:
		d.state = Paused
		if app.Err() != nil {
			d.notice, d.interrupted = "Interrompu à la fermeture de l'appli", true
		}
	default:
		d.state, d.err, d.kind = Failed, err.Error(), kindOf(err)
	}
	st, name, elapsed, size, kind := d.state, d.name, d.elapsed, d.size, d.kind
	go d.finished_(st, name, elapsed, size, kind, err) // hors verrou : journal et notifications
}

// finished_ journalise la fin d'une session et prévient l'utilisateur.
func (d *Download) finished_(st State, name string, elapsed float64, size int64, kind ErrKind, err error) {
	switch st {
	case Done:
		d.logf(lvInfo, 0, "Terminé en %s (moyenne %s/s)", fmtDur(elapsed), fmtBytes(int64(float64(size)/max(.1, elapsed))))
		d.notify("done", "Téléchargement terminé", name)
	case Exists:
		d.logf(lvWarn, 0, "Un fichier du même nom existe déjà : en attente de décision")
		d.notify("exists", "Fichier déjà présent", name+" : télécharger quand même, remplacer ou annuler ?")
	case TorrentAsk:
		d.logf(lvInfo, 0, "Fichier torrent : en attente de décision (module torrent ou téléchargement normal)")
		d.notify(notifyTorrent, "Fichier torrent", name+" : l'envoyer au module torrent ou le télécharger ?")
	case Sent:
		d.sentNote()
	case Paused:
		d.logf(lvInfo, 0, "En pause")
	case Failed:
		d.logf(lvError, 0, "Échec : %v", err)
		if kind == KindLink {
			d.notify("linkDead", "Lien mort : "+name, err.Error())
		} else {
			d.notify("error", "Échec : "+name, err.Error())
		}
	}
}

// ---------- interrogation du serveur ----------

type remoteInfo struct {
	size    int64
	ranges  bool
	etag    string
	lastMod string
	ctype   string
	name    string
}

// remote demande l'octet 0 seulement : un 206 avec Content-Range donne la taille et prouve
// que le serveur accepte les plages ; un 200 force une seule connexion.
func (d *Download) remote(ctx context.Context, u string) (*remoteInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fail(KindLink, "adresse invalide : %v", err)
	}
	req.Header.Set("Range", "bytes=0-0")
	resp, err := d.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fail(KindNetwork, "serveur injoignable : %v", err)
	}
	resp.Body.Close()
	if err := statusErr(resp); err != nil {
		return nil, err
	}
	r := &remoteInfo{size: -1, etag: resp.Header.Get("ETag"), lastMod: resp.Header.Get("Last-Modified"), name: fileName(resp)}
	r.ctype, _, _ = mime.ParseMediaType(resp.Header.Get("Content-Type"))
	switch resp.StatusCode {
	case http.StatusPartialContent:
		if _, total, ok := strings.Cut(resp.Header.Get("Content-Range"), "/"); ok {
			r.size, _ = strconv.ParseInt(total, 10, 64)
		}
		r.ranges = r.size > 0
	case http.StatusOK:
		r.size = resp.ContentLength
	default:
		return nil, fail(KindNetwork, "le serveur a répondu %s", resp.Status)
	}
	return r, nil
}

// statusErr classe les réponses qui signifient « ce lien ne mène plus au fichier ».
func statusErr(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusGone:
		return fail(KindLink, "le lien ne répond plus (%s)", resp.Status)
	case http.StatusUnauthorized, http.StatusForbidden:
		return fail(KindLink, "accès refusé (%s) : lien expiré ou protégé ?", resp.Status)
	}
	return nil
}

func isHTML(ct string) bool { return ct == "text/html" || ct == "application/xhtml+xml" }

// probe : premier lancement. Crée le fichier partiel à sa taille finale (préallocation) et découpe en parties.
func (d *Download) probe(ctx context.Context, newURL string) error {
	d.mu.Lock()
	if newURL != "" {
		d.url = newURL
	}
	u, dir, tmp, ifExists := d.url, d.dir, d.tempDir, d.ifExists
	d.state = Probing
	d.mu.Unlock()

	d.logf(lvInfo, 0, "Interrogation du serveur : %s", u)
	r, err := d.remote(ctx, u)
	if err != nil {
		return err
	}
	d.logf(lvInfo, 0, "Fichier « %s », %s, type %s, reprises par plages : %s", r.name, fmtBytes(r.size), orDash(r.ctype), yesNo(r.ranges))
	if isTorrentFile(r) {
		switch d.torrentAction() {
		case "ask":
			d.mu.Lock()
			d.name = r.name
			d.mu.Unlock()
			return errTorrentAsk
		case "send":
			if r.size <= maxTorrentBytes {
				return d.sendTorrent(ctx, u, r.name)
			}
			d.logf(lvWarn, 0, "Fichier torrent trop gros pour le module torrent (%s) : téléchargé normalement", fmtBytes(r.size))
		}
	}
	if isHTML(r.ctype) {
		return fail(KindLink, "le lien renvoie une page web (HTML) et non un fichier : lien expiré, page de connexion ou d'erreur ?")
	}
	if r.size <= 0 {
		return fail(KindLink, "taille du fichier inconnue (non géré dans cette version)")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fail(KindDisk, "dossier de destination : %v", err)
	}
	p, part := filepath.Join(dir, r.name), ""
	if st, err := os.Stat(p); err == nil && !st.IsDir() && ifExists != IfExistsReplace {
		if ifExists == IfExistsAsk {
			d.mu.Lock()
			d.name, d.path = r.name, p
			d.notice = fmt.Sprintf("Déjà présent : %s, modifié le %s", fmtBytes(st.Size()), st.ModTime().Format("02/01/2006 à 15:04"))
			d.mu.Unlock()
			return errExists
		}
		p = uniquePath(dir, r.name) // IfExistsRename
	} else if ifExists != IfExistsReplace {
		p = uniquePath(dir, r.name) // un .part du même nom (autre téléchargement en cours) : nom numéroté
	}
	switch {
	case tmp != "":
		part = filepath.Join(tmp, filepath.Base(p)+"."+d.ID+".part")
	case ifExists == IfExistsReplace:
		part = p + "." + d.ID + ".part" // ne touche pas un éventuel autre .part du même nom
	default:
		part = p + ".part"
	}
	f, err := createPart(part, r.size)
	if err != nil {
		return err
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.name, d.path, d.part, d.size, d.file = filepath.Base(p), p, part, r.size, f
	d.ranges, d.etag, d.lastMod, d.ctype = r.ranges, r.etag, r.lastMod, r.ctype
	d.layoutLocked()
	d.state = Downloading
	d.logfLocked(lvInfo, 0, "Destination : %s (fichier partiel %s)", p, part)
	return nil
}

func createPart(part string, size int64) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(part), 0o755); err != nil {
		return nil, fail(KindDisk, "dossier temporaire : %v", err)
	}
	f, err := os.OpenFile(part, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, fail(KindDisk, "fichier partiel : %v", err)
	}
	if err := f.Truncate(size); err != nil { // préallocation : chaque connexion écrit directement à sa position
		f.Close()
		return nil, fail(KindDisk, "préallocation de %s : %v (espace disque ?)", fmtBytes(size), err)
	}
	return f, nil
}

// layoutLocked découpe le fichier en parties égales, toutes libres, et prépare les connexions.
func (d *Download) layoutLocked() {
	parts, nconn := d.nparts, d.nconn
	if !d.ranges {
		parts, nconn = 1, 1
	}
	parts = max(1, min(parts, int(d.size/minPart)))
	per := d.size / int64(parts)
	d.segs = d.segs[:0]
	for i := 0; i < parts; i++ {
		s := &segment{start: int64(i) * per, end: int64(i+1) * per, conn: -1}
		if i == parts-1 {
			s.end = d.size
		}
		s.pos.Store(s.start)
		d.segs = append(d.segs, s)
	}
	d.splits = 0
	d.resetConnsLocked(nconn)
}

// resetConnsLocked : nouvelles connexions ; les parties non terminées redeviennent libres.
func (d *Download) resetConnsLocked(nconn int) {
	for _, s := range d.segs {
		if !s.done && s.pos.Load() >= s.end {
			s.done = true
		}
		if !s.done {
			s.conn = -1
		}
	}
	d.conns = d.conns[:0]
	for i := 0; i < nconn; i++ {
		d.conns = append(d.conns, &conn{id: i, state: "connecting"})
	}
}

// ---------- reprise ----------

// prepareResume vérifie, avant d'écrire quoi que ce soit, que le lien mène toujours au même fichier
// et que les données déjà reçues sont bonnes, puis repart exactement du bon endroit.
func (d *Download) prepareResume(ctx context.Context, newURL string) error {
	d.mu.Lock()
	d.state, d.notice = Checking, ""
	u := d.url
	if newURL != "" {
		u = newURL
	}
	size, etag, lastMod, ctype, part := d.size, d.etag, d.lastMod, d.ctype, d.part
	d.mu.Unlock()

	d.logf(lvInfo, 0, "Reprise : vérification du lien %s", u)
	r, err := d.remote(ctx, u)
	if err != nil {
		return err
	}
	switch {
	case isHTML(r.ctype) && !isHTML(ctype):
		return fail(KindLink, "le lien renvoie maintenant une page web (HTML) au lieu du fichier")
	case r.size != size:
		return fail(KindLink, "le fichier distant ne fait plus la même taille (%s au lieu de %s) : ce n'est plus le même fichier", fmtBytes(r.size), fmtBytes(size))
	case etag != "" && r.etag != "" && etag != r.etag:
		return fail(KindLink, "le fichier distant a changé depuis le début du téléchargement (ETag différent)")
	case etag == "" && lastMod != "" && r.lastMod != "" && lastMod != r.lastMod:
		return fail(KindLink, "le fichier distant a changé depuis le début du téléchargement (date de modification différente)")
	}

	var notice string
	f, ferr := os.OpenFile(part, os.O_RDWR, 0)
	if ferr == nil {
		if fi, err := f.Stat(); err != nil || fi.Size() != size {
			f.Close()
			ferr = errors.New("taille du fichier partiel incorrecte")
		}
	}
	if ferr != nil || !r.ranges {
		if ferr == nil {
			f.Close()
		}
		if f, err = createPart(part, size); err != nil {
			return err
		}
		d.mu.Lock()
		d.ranges = r.ranges
		d.layoutLocked()
		d.mu.Unlock()
		notice = "Fichier partiel introuvable ou incomplet : téléchargement repris depuis zéro"
		if ferr == nil {
			notice = "Le serveur n'accepte plus les reprises : téléchargement recommencé depuis zéro"
		}
	} else {
		if notice, err = d.checkSeams(ctx, f, u); err != nil {
			f.Close()
			return err
		}
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if u != d.url {
		d.url, d.etag, d.lastMod, d.ctype = u, r.etag, r.lastMod, r.ctype
	}
	d.file, d.notice = f, notice
	d.resetConnsLocked(d.nconn)
	d.state = Downloading
	if notice != "" {
		lv := lvInfo
		if strings.Contains(notice, "douteux") || strings.Contains(notice, "zéro") {
			lv = lvWarn
		}
		d.logfLocked(lv, 0, "%s", notice)
		if strings.Contains(notice, "douteux") {
			go d.notify("doubtful", "Reprise vérifiée : "+d.name, notice)
		}
	}
	return nil
}

// checkSeams compare avec le serveur les derniers octets reçus avant chaque point d'arrêt.
// Un raccord douteux (données jamais écrites sur le disque après une coupure de courant…)
// fait reculer la partie jusqu'à un endroit sûr. Le tout début du fichier est aussi comparé :
// s'il diffère, ce n'est plus le même fichier.
func (d *Download) checkSeams(ctx context.Context, f *os.File, u string) (string, error) {
	type chk struct {
		seg        *segment
		start, pos int64
	}
	var list []chk
	var head int64
	d.mu.Lock()
	for _, s := range d.segs {
		p := s.pos.Load()
		if !s.done && p > s.start {
			list = append(list, chk{s, s.start, p})
		}
		if s.start == 0 && (s.done || p >= min(seamWindow, d.size)) {
			head = min(seamWindow, d.size)
		}
	}
	d.mu.Unlock()

	if head > 0 {
		ok, err := d.sameBytes(ctx, f, u, 0, head)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", fail(KindLink, "le contenu distant ne correspond plus au fichier partiel (même taille, données différentes)")
		}
	}
	var rewound int64
	for _, c := range list {
		pos := c.pos
		for pos > c.start {
			w := min(int64(seamWindow), pos-c.start)
			ok, err := d.sameBytes(ctx, f, u, pos-w, pos)
			if err != nil {
				return "", err
			}
			if ok {
				break
			}
			np := max(c.start, pos-seamRewind)
			np -= (np - c.start) % splitAlign
			rewound += pos - np
			pos = np
		}
		c.seg.pos.Store(pos)
	}
	if len(list) == 0 {
		return "", nil
	}
	msg := fmt.Sprintf("Raccord vérifié sur %d partie(s) : reprise exacte", len(list))
	if rewound > 0 {
		msg = fmt.Sprintf("Raccord vérifié sur %d partie(s) : %s douteux seront re-téléchargés", len(list), fmtBytes(rewound))
	}
	return msg, nil
}

// sameBytes : les octets [from, to) du fichier local sont-ils identiques à ceux du serveur ?
func (d *Download) sameBytes(ctx context.Context, f *os.File, u string, from, to int64) (bool, error) {
	local := make([]byte, to-from)
	if _, err := f.ReadAt(local, from); err != nil {
		return false, fail(KindDisk, "lecture du fichier partiel : %v", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to-1))
	resp, err := d.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, fail(KindNetwork, "contrôle du raccord : %v", err)
	}
	defer resp.Body.Close()
	if err := statusErr(resp); err != nil {
		return false, err
	}
	if resp.StatusCode != http.StatusPartialContent {
		return false, fail(KindLink, "contrôle du raccord : réponse %s au lieu de 206", resp.Status)
	}
	remote := make([]byte, len(local))
	if _, err := io.ReadFull(resp.Body, remote); err != nil {
		return false, fail(KindNetwork, "contrôle du raccord : %v", err)
	}
	return bytes.Equal(local, remote), nil
}

// ---------- transfert ----------

func (d *Download) transfer(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d.mu.Lock()
	conns := append([]*conn(nil), d.conns...)
	d.mu.Unlock()
	var wg sync.WaitGroup
	errc := make(chan error, len(conns))
	for _, c := range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := d.worker(ctx, c); err != nil && !errors.Is(err, context.Canceled) {
				errc <- err
				cancel() // une connexion en échec définitif arrête tout le téléchargement (reprenable)
			}
		}()
	}
	wg.Wait()
	select {
	case err := <-errc:
		return err
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	var got int64
	for _, s := range d.segs {
		got += s.pos.Load() - s.start
	}
	if got != d.size {
		return fmt.Errorf("incohérence : %d octets reçus sur %d", got, d.size)
	}
	return nil
}

func (d *Download) worker(ctx context.Context, c *conn) error {
	for {
		d.mu.Lock()
		if c.seg == nil {
			c.seg = d.nextLocked(c)
		}
		seg := c.seg
		if seg == nil {
			c.state = "idle"
		}
		d.mu.Unlock()
		if seg == nil {
			return nil
		}
		err := d.fetch(ctx, c, seg)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			kind := kindOf(err)
			d.mu.Lock()
			c.attempts++
			d.drops++
			giveUp := kind == KindDisk || (kind == KindLink && c.attempts >= 2) || c.attempts > maxRetries || !d.ranges
			if giveUp {
				d.mu.Unlock()
				d.logf(lvError, c.id+1, "Abandon après %d tentative(s) : %v", c.attempts, err)
				if kind == KindDisk || kind == KindLink {
					return err
				}
				return fmt.Errorf("connexion %d : %w", c.id+1, err)
			}
			wait := time.Duration(math.Min(8, 0.5*math.Pow(2, float64(c.attempts-1)))*float64(time.Second)) +
				time.Duration(rand.IntN(400))*time.Millisecond
			c.state, c.retryAt = "retry", time.Now().Add(wait)
			att := c.attempts
			d.mu.Unlock()
			d.logf(lvWarn, c.id+1, "Coupure : %v ; nouvel essai dans %.1f s (tentative %d)", err, wait.Seconds(), att)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
			continue
		}
		d.mu.Lock()
		c.attempts = 0
		seg.done = true
		c.seg = nil
		d.mu.Unlock()
		d.logf(lvDebug, c.id+1, "Partie %s → %s terminée", fmtBytes(seg.start), fmtBytes(seg.end))
	}
}

// nextLocked : la prochaine partie libre (dans l'ordre du fichier), sinon la moitié
// de la plus grosse partie restante d'une autre connexion. Appelé sous d.mu.
func (d *Download) nextLocked(c *conn) *segment {
	var best *segment
	for _, s := range d.segs {
		if !s.done && s.conn < 0 && (best == nil || s.start < best.start) {
			best = s
		}
	}
	if best != nil {
		best.conn = c.id
		c.state = "connecting"
		d.logfLocked(lvDebug, c.id+1, "Prend la partie %s → %s (%s)", fmtBytes(best.pos.Load()), fmtBytes(best.end), fmtBytes(best.end-best.pos.Load()))
		return best
	}
	return d.stealLocked(c)
}

func (d *Download) stealLocked(c *conn) *segment {
	if !d.ranges {
		return nil
	}
	var best *segment
	var rem int64
	for _, s := range d.segs {
		if s.done || s.conn < 0 || s.conn == c.id {
			continue
		}
		if r := s.end - s.pos.Load(); r > rem {
			best, rem = s, r
		}
	}
	if best == nil || rem < minSplit {
		return nil
	}
	pos := best.pos.Load()
	mid := pos + rem/2
	mid -= mid % splitAlign
	if mid <= pos+int64(d.buf) { // marge : le tampon en cours de l'autre connexion ne dépasse jamais la coupe
		return nil
	}
	ns := &segment{start: mid, end: best.end, conn: c.id}
	ns.pos.Store(mid)
	best.end = mid
	d.segs = append(d.segs, ns)
	d.splits++
	c.state = "connecting"
	d.logfLocked(lvInfo, c.id+1, "Partage : reprend %s à la connexion %d (%s → %s)", fmtBytes(ns.end-mid), best.conn+1, fmtBytes(mid), fmtBytes(ns.end))
	return ns
}

// fetch télécharge seg depuis sa position courante jusqu'à sa fin (qui peut reculer en cours de route).
func (d *Download) fetch(ctx context.Context, c *conn, seg *segment) error {
	d.mu.Lock()
	pos, end := seg.pos.Load(), seg.end
	u, ranges, ctype := d.url, d.ranges, d.ctype
	c.state = "connecting"
	d.mu.Unlock()
	if pos >= end {
		return nil
	}

	rctx, rcancel := context.WithCancel(ctx)
	defer rcancel()
	idle := time.AfterFunc(idleLimit, rcancel) // chien de garde : relance si plus rien n'arrive
	defer idle.Stop()

	req, err := http.NewRequestWithContext(rctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if ranges {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", pos, end-1))
	}
	d.logf(lvDebug, c.id+1, "Connexion : octets %s → %s", fmtBytes(pos), fmtBytes(end))
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := statusErr(resp); err != nil {
		return err
	}
	if ranges && resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("réponse %s au lieu de 206", resp.Status)
	}
	if !ranges && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("réponse %s", resp.Status)
	}
	if ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); isHTML(ct) && !isHTML(ctype) {
		return fail(KindLink, "le serveur renvoie une page web (HTML) au lieu des données : lien expiré ?")
	}

	d.mu.Lock()
	c.state = "active"
	f, size := d.file, d.buf
	d.mu.Unlock()
	d.logf(lvDebug, c.id+1, "Connectée (%s)", resp.Status)

	// Les données reçues sont regroupées dans le tampon puis écrites d'un coup : moins d'appels
	// au système. Un tampon pas plein est quand même écrit après flushEvery (débit affiché fluide).
	buf := make([]byte, max(size, 64<<10))
	filled, lastWrite := 0, time.Now()
	write := func() error {
		if filled == 0 {
			return nil
		}
		p := seg.pos.Load()
		if _, werr := f.WriteAt(buf[:filled], p); werr != nil {
			return fail(KindDisk, "écriture : %v (espace disque ?)", werr)
		}
		seg.pos.Add(int64(filled)) // après l'écriture : une position enregistrée ne dépasse jamais les données écrites
		c.bytes.Add(int64(filled))
		d.unsynced.Add(int64(filled))
		filled, lastWrite = 0, time.Now()
		return nil
	}
	for {
		d.mu.Lock()
		end = seg.end
		d.mu.Unlock()
		pos = seg.pos.Load() + int64(filled)
		if pos >= end {
			return write()
		}
		want := min(int64(len(buf)-filled), end-pos)
		own, all := d.limiters()
		if k := readCap(own, all); k > 0 { // plafond de débit : petites lectures, débit régulier
			want = min(want, int64(k))
		}
		n, rerr := resp.Body.Read(buf[filled : int64(filled)+want])
		if n > 0 {
			idle.Reset(idleLimit)
			filled += n
			if err := d.throttle(rctx, n); err != nil {
				if werr := write(); werr != nil {
					return werr
				}
				return err
			}
			idle.Reset(idleLimit)
		}
		if filled == len(buf) || pos+int64(n) >= end || rerr != nil || time.Since(lastWrite) >= flushEvery {
			if err := write(); err != nil {
				return err
			}
		}
		if rerr != nil {
			if seg.pos.Load() >= end {
				return nil
			}
			if rerr == io.EOF {
				return io.ErrUnexpectedEOF
			}
			return rerr
		}
	}
}

// ---------- écriture forcée sur le disque ----------

// syncIfDue force l'écriture sur le disque (Sync) quand assez de données ont été écrites
// ou que le délai est dépassé, puis retient les positions sûres pour le fichier d'état.
// limiters : plafond propre au téléchargement, puis plafond global (nil hors module, dans les tests).
func (d *Download) limiters() (own, all *limiter) {
	if d.mod != nil {
		all = &d.mod.lim
	}
	return &d.lim, all
}

// throttle attend que les plafonds de débit autorisent les n octets qui viennent d'arriver.
func (d *Download) throttle(ctx context.Context, n int) error {
	own, all := d.limiters()
	if err := own.wait(ctx, n); err != nil {
		return err
	}
	if all != nil {
		return all.wait(ctx, n)
	}
	return nil
}

func (d *Download) syncIfDue(maxBytes int64, maxDelay time.Duration) bool {
	d.mu.Lock()
	f, pending := d.file, d.unsynced.Load()
	if f == nil || !d.running || pending == 0 || (pending < maxBytes && time.Since(d.lastSync) < maxDelay) {
		d.mu.Unlock()
		return false
	}
	pos := d.segRecordsLocked() // relevées AVANT le Sync : leurs données sont déjà écrites
	d.mu.Unlock()
	t := time.Now()
	if err := f.Sync(); err != nil { // fichier refermé entre-temps (fin, pause) : rien à faire
		return false
	}
	d.unsynced.Add(-pending)
	d.mu.Lock()
	if d.running && d.file == f {
		d.synced, d.lastSync = pos, time.Now()
	}
	d.mu.Unlock()
	d.logf(lvDebug, 0, "Écriture forcée sur le disque : %s en %d ms", fmtBytes(pending), time.Since(t).Milliseconds())
	return true
}

func (d *Download) segRecordsLocked() []segRecord {
	out := make([]segRecord, 0, len(d.segs))
	for _, s := range d.segs {
		out = append(out, segRecord{Start: s.start, Pos: s.pos.Load(), End: s.end, Conn: s.conn, Done: s.done})
	}
	return out
}

// ---------- journal et notifications ----------

func (d *Download) logf(lv, conn int, format string, a ...any) {
	if d.mod == nil || !d.mod.jr.enabled(lv) { // niveau filtré avant même de fabriquer la ligne
		return
	}
	d.mod.jr.add(d.ID, lv, conn, fmt.Sprintf(format, a...))
}

// logfLocked : même chose, appelé sous d.mu (n'utilise pas le verrou).
func (d *Download) logfLocked(lv, conn int, format string, a ...any) { d.logf(lv, conn, format, a...) }

func (d *Download) notify(kind, title, body string) {
	if d.mod != nil {
		d.mod.notify(kind, d.ID, title, body)
	}
}

func fmtDur(sec float64) string {
	s := int(sec + .5)
	if s >= 3600 {
		return fmt.Sprintf("%d h %02d min", s/3600, s%3600/60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func yesNo(b bool) string {
	if b {
		return "oui"
	}
	return "non"
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// ---------- fin ----------

// hash calcule l'empreinte SHA-256 du fichier reçu.
// (Pas de comparaison : le serveur ne fournit pas d'empreinte de référence dans cette version.)
func (d *Download) hash(ctx context.Context) error {
	d.logf(lvInfo, 0, "Calcul de l'empreinte SHA-256")
	d.mu.Lock()
	d.state = Verifying
	d.verified.Store(0)
	f := d.file
	d.mu.Unlock()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	var off int64
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, err := f.ReadAt(buf, off)
		if n > 0 {
			h.Write(buf[:n])
			off += int64(n)
			d.verified.Store(off)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(KindDisk, "lecture pour l'empreinte : %v", err)
		}
	}
	d.mu.Lock()
	d.sha = hex.EncodeToString(h.Sum(nil))
	d.mu.Unlock()
	return nil
}

// finalize place le fichier à sa destination : simple renommage, ou copie si le dossier
// temporaire est sur un autre disque.
func (d *Download) finalize(ctx context.Context) error {
	d.mu.Lock()
	f, part, dst, replace := d.file, d.part, d.path, d.ifExists == IfExistsReplace
	d.file = nil
	d.mu.Unlock()
	f.Sync()
	f.Close()
	// un fichier du même nom est apparu entre-temps : nom numéroté, sauf si l'utilisateur a choisi de remplacer
	// (os.Rename remplace alors le fichier existant)
	if _, err := os.Stat(dst); err == nil && !replace {
		dst = freeName(filepath.Dir(dst), filepath.Base(dst))
	}
	if err := os.Rename(part, dst); err != nil {
		d.mu.Lock()
		d.state = Moving
		d.mu.Unlock()
		if err := copyFile(ctx, part, dst); err != nil {
			os.Remove(dst)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fail(KindDisk, "déplacement vers %s : %v", dst, err)
		}
		os.Remove(part)
	}
	d.mu.Lock()
	d.path, d.name = dst, filepath.Base(dst)
	d.mu.Unlock()
	return nil
}

func copyFile(ctx context.Context, src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	buf := make([]byte, 4<<20)
	for {
		if ctx.Err() != nil {
			out.Close()
			return ctx.Err()
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				out.Close()
				return err
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			return rerr
		}
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// ---------- instantanés envoyés à l'interface ----------

type ConnSnap struct {
	ID      int     `json:"id" doc:"Numéro de la connexion (0…), aussi l'indice de sa couleur"`
	State   string  `json:"state" enum:"connecting,active,retry,idle"`
	Speed   float64 `json:"speed" doc:"Octets/s (moyenne glissante ~0,6 s)"`
	Bytes   int64   `json:"bytes" doc:"Octets reçus par cette connexion depuis le (re)démarrage"`
	RetryIn float64 `json:"retryIn" doc:"Secondes avant la prochaine tentative (état retry)"`
}

type SegSnap struct {
	Start int64 `json:"start"`
	Pos   int64 `json:"pos"`
	End   int64 `json:"end"`
	Conn  int   `json:"conn" doc:"Connexion propriétaire, -1 si la partie est encore libre"`
	Done  bool  `json:"done"`
}

type Snapshot struct {
	ID          string     `json:"id"`
	URL         string     `json:"url"`
	Name        string     `json:"name"`
	Path        string     `json:"path" doc:"Fichier final"`
	Part        string     `json:"part" doc:"Fichier partiel pendant le téléchargement"`
	Size        int64      `json:"size"`
	Received    int64      `json:"received"`
	Verified    int64      `json:"verified" doc:"Octets déjà passés dans le calcul d'empreinte"`
	Speed       float64    `json:"speed"`
	State       State      `json:"state" enum:"queued,probing,checking,downloading,verifying,moving,done,error,paused,exists,torrent,sent" doc:"exists : un fichier du même nom existe déjà, voir /resolve. torrent : fichier .torrent, l'envoyer au module torrent ou le télécharger (voir /resolve). sent : envoyé au module torrent"`
	Error       string     `json:"error,omitempty"`
	ErrorKind   ErrKind    `json:"errorKind,omitempty" enum:"link,network,disk" doc:"link : proposer un nouveau lien"`
	Notice      string     `json:"notice,omitempty" doc:"Information de reprise (raccord vérifié, interruption…)"`
	SHA256      string     `json:"sha256,omitempty"`
	Connections int        `json:"connections"`
	Parts       int        `json:"parts"`
	Splits      int        `json:"splits"`
	Drops       int        `json:"drops"`
	Elapsed     float64    `json:"elapsed"`
	Created     time.Time  `json:"created"`
	Finished    *time.Time `json:"finished,omitempty"`
	Missing     bool       `json:"missing,omitempty" doc:"Le fichier (final, ou partiel en pause) n'existe plus sur le disque"`
	LimitMBps   int        `json:"limitMBps,omitempty" doc:"Plafond propre à ce téléchargement (Mo/s) ; absent : seulement le plafond global"`
	Interrupted bool       `json:"interrupted,omitempty" doc:"Interrompu par la fermeture de l'appli (repris au démarrage selon Réglages → Système)"`
	TorrentID   string     `json:"torrentId,omitempty" doc:"État sent : empreinte du torrent dans le module torrent"`
	Conns       []ConnSnap `json:"conns,omitzero" doc:"Connexions ; absent en mode allégé (light=true)"`
	Segments    []SegSnap  `json:"segments,omitzero" doc:"Plages du fichier ; absent en mode allégé (light=true)"`
}

// light : sans connexions ni plages (toujours présentes, éventuellement vides, sinon).
func (s Snapshot) light() Snapshot {
	s.Conns, s.Segments = nil, nil
	return s
}

func (d *Download) isActive() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state.active()
}

// snapshot fige l'état ; dt > 0 met aussi à jour les débits (moyenne glissante ~0,6 s).
func (d *Download) snapshot(dt float64) Snapshot {
	d.mu.Lock()
	defer d.mu.Unlock()
	k := 0.0
	if dt > 0 {
		k = 1 - math.Exp(-dt/0.6)
	}
	s := Snapshot{ID: d.ID, URL: d.url, Name: d.name, Path: d.path, Part: d.part, Size: d.size, State: d.state,
		Error: d.err, ErrorKind: d.kind, Notice: d.notice, SHA256: d.sha, Connections: d.nconn, Parts: d.nparts,
		Splits: d.splits, Drops: d.drops, Verified: d.verified.Load(), Elapsed: d.elapsed, Created: d.created, Missing: d.missing,
		LimitMBps: d.limitMBps, Interrupted: d.interrupted, TorrentID: d.torrentID,
		Conns: make([]ConnSnap, 0, len(d.conns)), Segments: make([]SegSnap, 0, len(d.segs))}
	if !d.finished.IsZero() {
		f := d.finished
		s.Finished = &f
	}
	if s.Name == "" {
		s.Name = d.url
	}
	if !d.started.IsZero() {
		s.Elapsed += time.Since(d.started).Seconds()
	}
	for _, c := range d.conns {
		b := c.bytes.Load()
		if dt > 0 {
			inst := float64(b-c.last) / dt
			c.last = b
			if c.state != "active" {
				inst = 0
			}
			c.speed += (inst - c.speed) * k
		}
		cs := ConnSnap{ID: c.id, State: c.state, Speed: c.speed, Bytes: b}
		if c.state == "retry" {
			cs.RetryIn = math.Max(0, time.Until(c.retryAt).Seconds())
		}
		if !d.state.active() {
			cs.State, cs.Speed = "idle", 0
		}
		s.Conns = append(s.Conns, cs)
		s.Speed += cs.Speed
	}
	for _, g := range d.segs {
		p := g.pos.Load()
		s.Received += p - g.start
		s.Segments = append(s.Segments, SegSnap{Start: g.start, Pos: p, End: g.end, Conn: g.conn, Done: g.done})
	}
	return s
}

func fmtBytes(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.2f Go", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1f Mo", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.0f Ko", float64(n)/1e3)
	}
	return fmt.Sprintf("%d o", n)
}
