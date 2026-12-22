package torrent

// Moteur réel : un seul client anacrolix pour tous les torrents du module, réglé comme les essais
// l'ont validé (seed, connexions rapides, relance des pairs, 512 Mio de pièces en cours), avec les
// valeurs de Réglages → Torrents (réseau et réglages fins). Les réglages sont fixés à la création :
// quand ils changent, le module recrée le moteur (Module.RestartEngine).
//
// Pièces vérifiées : une seule base bolt (sans CGO) pour tous les torrents, dans le dossier du module
// à côté de l'exe. Chaque torrent a son propre stockage de fichiers (son dossier de données), qui
// partage cette base. Pas de fichiers « .part » : avec eux, anacrolix revérifie à chaque chargement
// (reprise, rotation de la file) toutes les pièces reçues d'un fichier incomplet.
//
// Un torrent arrêté (pause, file d'attente, choix des fichiers, fini) n'est pas dans le client : il
// n'annonce rien, n'accepte aucun pair et ne garde aucune connexion. Il y est chargé pour la recherche
// des métadonnées, le téléchargement et le seed (handle.go).

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"time"

	g "github.com/anacrolix/generics"
	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"golang.org/x/time/rate"

	"ngblays-downloader/internal/core"
)

// EngineConfig : Réglages → Torrents (réseau et réglages fins), lus à la création du moteur.
type EngineConfig struct {
	StateDir string // base des pièces vérifiées

	Port       int
	UPnP       bool
	UTP        bool
	DHT        bool
	PEX        bool
	LSD        bool
	Encryption string // prefer, require, off

	Conns          int // connexions établies par torrent
	PipeMiB        int // pièces en cours (MaxUnverifiedBytes), tous torrents ; 0 = illimité
	DialRate       int // tentatives de connexion par seconde
	HalfOpen       int // ouvertures en cours par torrent
	HalfOpenTotal  int // ouvertures en cours, tous torrents
	DialTimeoutSec int
	Retry          bool // relance des pairs (peers.go)
	RetryDelay     time.Duration
	RetryMaxFails  int
	LowReserve     int

	JournalDir string // journal détaillé (engjournal.go) ; "" : sans
}

const (
	bookEvery = time.Second             // relevé de la relance des pairs
	statusTTL = 1500 * time.Millisecond // rapport d'état gardé (panneaux Pairs et Trackers)
)

type anEngine struct {
	cfg  EngineConfig
	warn string // base des pièces en mémoire seulement (voir NewEngine)
	cl   *torrent.Client
	pc   storage.PieceCompletion
	up   *rate.Limiter
	log  *slog.Logger
	lost *lostTracker
	self *selfAddr   // notre adresse publique, à écarter (selfaddr.go)
	jr   *engJournal // nil : sans journal détaillé

	mu      sync.Mutex
	handles map[string]*anHandle

	stMu   sync.Mutex
	stAt   time.Time
	raw    string
	status map[string]*torrentStatus

	stop chan struct{}
	done chan struct{}
}

// NewEngine crée le client anacrolix. Échoue si le port est pris.
//
// Si la base des pièces ne s'ouvre pas, le moteur démarre avec une base en mémoire (Warning) : la
// progression n'est pas gardée d'une session à l'autre, et chaque chargement d'un torrent revérifie
// ses fichiers. Cas connu : exe lancé depuis un dossier réseau, comme \\wsl.localhost\… (bbolt y
// échoue : « Incorrect function », pas de verrou ni de mappage mémoire). Une deuxième instance de
// l'appli n'est pas à craindre : Wails l'empêche (SingleInstanceLock).
func NewEngine(c EngineConfig) (Engine, error) {
	var warn string
	pc, err := storage.NewBoltPieceCompletion(c.StateDir)
	if err != nil {
		warn = fmt.Sprintf("%s : %v", c.StateDir, err)
		core.Log.Warnf("torrents : base des pièces vérifiées impossible à ouvrir (%s), base en mémoire : chaque reprise revérifiera les fichiers", warn)
		pc = storage.NewMapPieceCompletion()
	}
	e := &anEngine{cfg: c, warn: warn, pc: pc, handles: map[string]*anHandle{}, status: map[string]*torrentStatus{},
		up: rate.NewLimiter(rate.Inf, 0), lost: newLostTracker(), self: newSelfAddr(), stop: make(chan struct{}), done: make(chan struct{})}
	var bridge slogBridge
	if c.JournalDir != "" {
		if e.jr = openEngJournal(c.JournalDir, time.Now()); e.jr != nil {
			bridge.j = e.jr.journal
		}
	}
	e.log = slog.New(bridge)
	cc := e.clientConfig()
	cl, err := torrent.NewClient(cc)
	if err != nil {
		err = fmt.Errorf("client torrent (port %d) : %w", c.Port, err)
		e.jr.failed(err)
		pc.Close()
		return nil, err
	}
	e.cl = cl
	e.jr.started(e, cc)
	go e.loop()
	return e, nil
}

// clientConfig : réglages du client anacrolix d'après EngineConfig.
func (e *anEngine) clientConfig() *torrent.ClientConfig {
	c, cc := e.cfg, torrent.NewDefaultClientConfig()
	cc.ListenPort = c.Port
	// Stockage par défaut : jamais utilisé (chaque torrent a le sien), mais sans lui anacrolix
	// ouvrirait une deuxième base de pièces dans DataDir.
	cc.DataDir = c.StateDir
	cc.DefaultStorage = e.storageFor(c.StateDir)
	// Seed : sans lui, anacrolix fait du donnant-donnant strict et la réception s'effondre (essais
	// CarX : 1,4 Mio/s). L'envoi suit le plafond des réglages (SetUpLimit).
	cc.Seed = true
	cc.UploadRateLimiter = e.up
	cc.NoDHT = !c.DHT
	cc.DisablePEX = !c.PEX
	cc.DisableUTP = !c.UTP
	cc.NoDefaultPortForwarding = !c.UPnP
	if c.LSD {
		cc.LocalServiceDiscovery = &torrent.LocalServiceDiscoveryConfig{}
	}
	switch c.Encryption {
	case "require":
		cc.HeaderObfuscationPolicy = torrent.HeaderObfuscationPolicy{Preferred: true, RequirePreferred: true}
	case "off":
		cc.HeaderObfuscationPolicy = torrent.HeaderObfuscationPolicy{}
	default:
		cc.HeaderObfuscationPolicy = torrent.HeaderObfuscationPolicy{Preferred: true}
	}
	cc.EstablishedConnsPerTorrent = c.Conns
	cc.HalfOpenConnsPerTorrent = c.HalfOpen
	cc.TotalHalfOpenConns = c.HalfOpenTotal
	cc.TorrentPeersHighWater = max(500, c.Conns*4)
	cc.DialRateLimiter = rate.NewLimiter(rate.Limit(c.DialRate), max(1, c.DialRate))
	cc.NominalDialTimeout = time.Duration(c.DialTimeoutSec) * time.Second
	// libtorrent n'accepte qu'une connexion par IP : on garde nous-mêmes la meilleure des deux.
	cc.DropDuplicatePeerIds = true
	// Pièces en cours : 64 Mio par défaut chez anacrolix, soit 16 pièces de 4 Mio pour tous les
	// pairs ; 512 Mio : +20 % de débit et presque plus de blocs en double (essais CarX 5 et 6).
	cc.MaxUnverifiedBytes = int64(max(0, c.PipeMiB)) << 20
	cc.Slogger = e.log
	e.lost.hook(cc)
	e.self.hook(cc)
	if e.jr != nil {
		e.jr.hook(cc)
	}
	return cc
}

// storageFor : stockage des fichiers d'un torrent dans dir. Jamais fermé : le fermer fermerait la
// base des pièces, partagée (fermée par Close).
func (e *anEngine) storageFor(dir string) storage.ClientImpl {
	return storage.NewFileOpts(storage.NewFileClientOpts{ClientBaseDir: dir, PieceCompletion: e.pc, Logger: e.log,
		UsePartFiles: g.Some(false)})
}

func (e *anEngine) Add(src Source) (Handle, bool, error) {
	h, err := e.newHandle(src)
	if err != nil {
		return nil, false, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if old := e.handles[h.id]; old != nil {
		return old, false, nil
	}
	e.handles[h.id] = h
	return h, true, nil
}

// Warning : la base des pièces n'a pas pu être ouverte (progression non gardée) ; "" sinon.
func (e *anEngine) Warning() string { return e.warn }

func (e *anEngine) remove(id string) {
	e.mu.Lock()
	delete(e.handles, id)
	e.mu.Unlock()
}

func (e *anEngine) SetUpLimit(bps int64) {
	if bps <= 0 {
		e.up.SetLimit(rate.Inf)
		return
	}
	// rafale d'au moins 256 Kio : anacrolix envoie par blocs de 16 Kio, plusieurs à la fois
	e.up.SetBurst(int(max(bps, 256<<10)))
	e.up.SetLimit(rate.Limit(bps))
}

func (e *anEngine) Close() error {
	close(e.stop)
	<-e.done
	e.mu.Lock()
	hs := make([]*anHandle, 0, len(e.handles))
	for _, h := range e.handles {
		hs = append(hs, h)
	}
	e.mu.Unlock()
	for _, h := range hs {
		h.mu.Lock()
		h.closed = true
		h.mu.Unlock()
	}
	e.journalEnd()
	errs := e.cl.Close() // annonces « stopped » aux trackers, fermeture des fichiers
	if e.jr != nil {
		e.jr.close()
	}
	return errors.Join(append(errs, e.pc.Close())...)
}

// loop : une fois par seconde, connexions fermées (lost.go) et relance des pairs de chaque torrent chargé.
func (e *anEngine) loop() {
	defer close(e.done)
	t := time.NewTicker(bookEvery)
	defer t.Stop()
	for {
		select {
		case <-e.stop:
			return
		case now := <-t.C:
			e.collectLost(now)
			e.markSelf()
			if e.cfg.Retry {
				for _, h := range e.handleList() {
					h.relaunch(now)
				}
			}
			if e.jr != nil {
				e.journalTick(now)
			}
		}
	}
}

// markSelf : passe au client les adresses de nous-mêmes retenues depuis le dernier relevé (hors
// des rappels d'anacrolix : MarkSelfAddr prend son verrou).
func (e *anEngine) markSelf() {
	ips := e.self.take()
	if len(ips) == 0 {
		return
	}
	m, ok := any(e.cl).(selfMarker)
	port := e.cl.LocalPort()
	for _, ip := range ips {
		addr := netip.AddrPortFrom(ip, uint16(port))
		if ok {
			m.MarkSelfAddr(addr)
		}
		if e.jr != nil {
			e.jr.event("self", map[string]any{"addr": addr.String(), "marked": ok})
		}
	}
}

// handleList : les torrents du moteur, copiés pour être parcourus hors de e.mu.
func (e *anEngine) handleList() []*anHandle {
	e.mu.Lock()
	defer e.mu.Unlock()
	hs := make([]*anHandle, 0, len(e.handles))
	for _, h := range e.handles {
		hs = append(hs, h)
	}
	return hs
}

// torrentStatus : la part d'un torrent dans le rapport d'état d'anacrolix (nil s'il n'y est pas).
func (e *anEngine) torrentStatus(id string) *torrentStatus {
	_, st := e.statusAll()
	return st[id]
}

// statusAll : le rapport d'état d'anacrolix, brut et découpé par torrent (gardé statusTTL).
func (e *anEngine) statusAll() (string, map[string]*torrentStatus) {
	e.stMu.Lock()
	defer e.stMu.Unlock()
	if time.Since(e.stAt) >= statusTTL {
		var b strings.Builder
		e.cl.WriteStatus(&b)
		e.raw = b.String()
		e.status, e.stAt = splitStatus(e.raw), time.Now()
	}
	return e.raw, e.status
}

// fileDoneStored : octets vérifiés de chaque fichier d'après la base des pièces, pour un torrent qui
// n'est pas dans le client.
func (e *anEngine) fileDoneStored(ih metainfo.Hash, files []fileSpan, pieces int, pieceLen, total int64) []int64 {
	var runs []pieceRun
	for c := range storage.GetPieceCompletionRange(e.pc, ih, 0, pieces) {
		ok := c.Ok && c.Complete
		if n := len(runs); n > 0 && runs[n-1].complete == ok {
			runs[n-1].n++
		} else {
			runs = append(runs, pieceRun{n: 1, complete: ok})
		}
	}
	return fileDone(files, runs, pieceLen, total)
}

// forget : la base oublie les pièces d'un torrent retiré (un nouvel ajout revérifiera ses fichiers).
func (e *anEngine) forget(ih metainfo.Hash) error {
	if d, ok := e.pc.(storage.PieceCompletionTorrentDeleter); ok {
		return d.DeleteTorrent(ih)
	}
	return nil
}
