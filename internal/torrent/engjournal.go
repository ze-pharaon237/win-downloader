package torrent

// Journal détaillé des torrents (Réglages → Dev, avec dev.enabled) : journal.go branché sur le moteur.
// Un fichier par vie du moteur, <dossier du module>/journaux/torrents-AAAAMMJJ-HHMMSS.jsonl, et son
// rapport d'état -etat.txt ; les journalKeep plus récents sont gardés. Activer ou couper le journal
// recrée le moteur (le mode débogage d'anacrolix se règle à sa création).
//
// Plusieurs torrents dans un client, donc open, close, hp et peers portent l'empreinte du torrent
// (ih) ; tick reste une ligne par seconde (compteurs du client) avec la liste
// des torrents chargés (torrents) ; mode note chaque changement de mode d'un torrent (chargé,
// retiré, seed) et meta l'arrivée de ses métadonnées. Rien n'est écrit tant qu'aucun torrent n'est
// chargé (sauf les événements).

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/anacrolix/torrent"

	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/platform/proc"
)

const journalKeep = 10 // journaux gardés (les plus récents)

// engJournal : le journal et ce qu'il faut retenir d'un relevé au suivant. per n'est touché que par
// la boucle du moteur.
type engJournal struct {
	*journal
	vars0 map[string]int64
	cpu0  time.Duration
	per   map[*torrent.Torrent]*jtorrent
}

// jtorrent : relevé précédent d'un chargement de torrent.
type jtorrent struct {
	at                 time.Time
	rx, tx             int64
	retried, announces int
	meta               bool
}

// openEngJournal : nil si le dossier ou le fichier ne peut pas être créé (le moteur marche sans).
func openEngJournal(dir string, now time.Time) *engJournal {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		core.Log.Warnf("journal détaillé des torrents : %v", err)
		return nil
	}
	pruneJournals(dir, journalKeep-1)
	j := openJournal(filepath.Join(dir, "torrents-"+now.Format("20060102-150405")+".jsonl"), now)
	if j == nil {
		return nil
	}
	core.Log.Infof("journal détaillé des torrents : %s", j.path)
	return &engJournal{journal: j, vars0: expvarInts(), cpu0: proc.CPUTime(), per: map[*torrent.Torrent]*jtorrent{}}
}

// pruneJournals ne garde que les keep journaux les plus récents (et leurs rapports d'état).
func pruneJournals(dir string, keep int) {
	names, _ := filepath.Glob(filepath.Join(dir, "torrents-*.jsonl"))
	slices.Sort(names) // date dans le nom
	for _, n := range names[:max(0, len(names)-keep)] {
		os.Remove(n)
		os.Remove(strings.TrimSuffix(n, ".jsonl") + "-etat.txt")
	}
}

// hook : rappels du journal, en plus de ceux des pairs perdus (PeerConnClosed n'en prend qu'un).
func (j *engJournal) hook(cc *torrent.ClientConfig) {
	cc.Debug = true // anacrolix ne signale qu'ainsi la cause d'un échec de connexion
	cc.Callbacks.PeerConnAdded = append(cc.Callbacks.PeerConnAdded, j.added)
	if prev := cc.Callbacks.PeerConnClosed; prev != nil {
		cc.Callbacks.PeerConnClosed = func(pc *torrent.PeerConn) { prev(pc); j.closed(pc) }
	} else {
		cc.Callbacks.PeerConnClosed = j.closed
	}
	cc.Callbacks.StatusUpdated = append(cc.Callbacks.StatusUpdated, j.status)
	cc.Callbacks.PeerConnReadExtensionMessage = append(cc.Callbacks.PeerConnReadExtensionMessage, j.extMsg)
}

// started : première ligne, une fois le client créé.
func (j *engJournal) started(e *anEngine, cc *torrent.ClientConfig) {
	if j == nil {
		return
	}
	j.event("start", map[string]any{"at": j.start.Format(time.RFC3339), "engine": e.cfg, "port": e.cl.LocalPort(),
		"cfg": configFields(cc), "hpPatched": hpPatched(), "anacrolix": depVersion("github.com/anacrolix/torrent"),
		"go": runtime.Version(), "os": runtime.GOOS + "/" + runtime.GOARCH, "cpus": runtime.NumCPU(),
		"selfPatched": selfPatched(e.cl), "statusFile": j.statusFileName(), "network": e.cfg.DB.Network()})
}

// failed : le client n'a pas pu être créé.
func (j *engJournal) failed(err error) {
	if j == nil {
		return
	}
	j.end(map[string]any{"state": "error", "err": err.Error()})
	j.close()
}

// mode : un torrent change de mode (appelé sous h.mu : le journal ne prend aucun autre verrou).
func (j *engJournal) mode(h *anHandle, m Mode) {
	if j == nil {
		return
	}
	j.event("mode", map[string]any{"ih": h.id, "name": h.nameLocked(), "mode": modeName(m), "loaded": h.t != nil})
}

// nameLocked : nom du torrent (métadonnées, sinon dn du magnet) ; h.mu tenu.
func (h *anHandle) nameLocked() string {
	if h.meta != nil {
		return h.meta.Name
	}
	return h.name
}

func modeName(m Mode) string {
	switch m {
	case ModeDownload:
		return "download"
	case ModeSeed:
		return "seed"
	}
	return "stopped"
}

// tick : relevé d'une seconde, par la boucle du moteur (hors des rappels d'anacrolix).
func (e *anEngine) journalTick(now time.Time) {
	j := e.jr
	var rows []map[string]any
	var all []jpeers
	prev := map[*torrent.PeerConn]peerPrev{}
	seen := map[*torrent.Torrent]bool{}
	var metas []map[string]any
	for _, h := range e.handleList() {
		f, list, old, t, meta := h.journalSample(now, j)
		if f == nil {
			continue
		}
		seen[t] = true
		rows = append(rows, f)
		all = append(all, jpeers{ih: h.id, list: list})
		for c, p := range old {
			prev[c] = p
		}
		if meta != nil {
			metas = append(metas, meta)
		}
	}
	for t := range j.per {
		if !seen[t] {
			delete(j.per, t)
		}
	}
	for _, m := range metas {
		j.event("meta", m)
	}
	if len(rows) == 0 {
		j.tick(now, nil, prev) // fermetures en attente seulement
		return
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	cs := e.cl.Stats()
	j.tick(now, map[string]any{"torrents": rows, "cpu": (proc.CPUTime() - j.cpu0).Seconds(),
		"halfOpenAll": cs.ActiveHalfOpenAttempts, "hpUndialable": cs.NumPeersUndialableWithoutHolepunch,
		"hpDialed": cs.NumPeersUndialableWithoutHolepunchDialedAfterHolepunchConnect,
		"hpOnly":   cs.NumPeersDialableOnlyAfterHolepunch, "hpOK": cs.NumPeersDialedSuccessfullyAfterHolepunchConnect,
		"hpConn": cs.NumPeersProbablyOnlyConnectedDueToHolepunch,
		"lockQ":  cs.LockDomainTurnsQueued, "lockQMax": cs.LockDomainTurnsQueuedMax,
		"gor": runtime.NumGoroutine(), "heapMiB": float64(mem.HeapAlloc) / (1 << 20)}, prev)
	raw := ""
	if j.peersDue(now) {
		var st map[string]*torrentStatus
		raw, st = e.statusAll()
		for i := range all {
			if s := st[all[i].ih]; s != nil {
				all[i].snap = s.conns
			}
		}
	}
	j.peersAll(now, raw, all)
}

// journalEnd : dernier rapport d'état et ligne de fin, avant la fermeture du client.
func (e *anEngine) journalEnd() {
	j := e.jr
	if j == nil {
		return
	}
	j.finalStatus(clientStatus(e.cl))
	j.end(map[string]any{"state": "closed", "elapsed": time.Since(j.start).Seconds(),
		"cpuSec": (proc.CPUTime() - j.cpu0).Seconds(), "expvar": expvarDiff(j.vars0, expvarInts())})
}

// journalSample : la part d'un torrent chargé dans le relevé (f nil s'il n'est pas dans le client),
// ses pairs connectés, le relevé précédent de ses pairs (old : il décrit les connexions fermées
// depuis), et ses métadonnées si elles viennent d'arriver.
func (h *anHandle) journalSample(now time.Time, j *engJournal) (f map[string]any, list []PeerRow,
	old map[*torrent.PeerConn]peerPrev, t *torrent.Torrent, meta map[string]any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t = h.t
	if t == nil || h.book == nil {
		return nil, nil, nil, nil, nil
	}
	g := t.Stats()
	rx, tx := g.BytesReadUsefulData.Int64(), g.BytesWrittenData.Int64()
	s := j.per[t]
	if s == nil {
		s = &jtorrent{at: now, rx: rx, tx: tx, retried: h.book.retried, announces: h.book.announces}
		j.per[t] = s
	}
	var down, up float64
	if dt := now.Sub(s.at).Seconds(); dt > 0 {
		down, up = float64(rx-s.rx)/dt, float64(tx-s.tx)/dt
	}
	pieces := 0
	if h.info != nil {
		pieces = h.info.NumPieces()
		if !s.meta {
			s.meta = true
			meta = map[string]any{"ih": h.id, "name": h.info.BestName(), "size": h.info.TotalLength(),
				"pieces": pieces, "pieceLen": h.info.PieceLength, "files": len(h.spans)}
		}
	}
	pcs := t.PeerConns()
	n := countConns(pcs)
	old = h.book.prevRows
	list = h.book.rows(now, j.start, pcs, pieces)
	f = map[string]any{"ih": h.id, "mode": modeName(h.mode), "done": t.BytesCompleted(),
		"down": int64(finite(down, 0)), "up": int64(finite(up, 0)),
		"rx": rx, "rxAll": g.BytesReadData.Int64(), "tx": tx,
		"peers": g.ActivePeers, "seeds": g.ConnectedSeeders, "pending": g.PendingPeers, "halfOpen": g.HalfOpenPeers,
		"swarm": len(h.book.peers), "in": n.in, "tracker": n.tracker, "dht": n.dht, "pex": n.pex, "other": n.other,
		"utp": n.utp, "tcp": n.tcp, "retried": h.book.retried - s.retried, "announce": h.book.announces > s.announces,
		"dupIPs": h.book.dupIPs,
		"wire":   g.BytesRead.Int64(), "wireTx": g.BytesWritten.Int64(), "chunks": g.ChunksRead.Int64(),
		"chunksWasted": g.ChunksReadWasted.Int64(), "piecesGood": g.PiecesDirtiedGood.Int64(),
		"piecesBad": g.PiecesDirtiedBad.Int64(), "hashBad": g.PiecesHashedBad.Int64(), "complete": g.PiecesComplete,
		"hashQ": g.PiecesQueuedForHash + g.PiecesHashing, "total": g.TotalPeers}
	s.at, s.rx, s.tx, s.retried, s.announces = now, rx, tx, h.book.retried, h.book.announces
	return f, list, old, t, meta
}
