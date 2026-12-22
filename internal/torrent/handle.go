package torrent

// Un torrent du moteur réel (engine_anacrolix.go). Il n'est dans le client anacrolix que lorsque le
// module le veut actif (ModeDownload, ModeSeed) ; arrêté, il en est retiré, et ce qu'on affiche
// (progression, cumuls) vient de ce qu'il avait au retrait ou de la base des pièces.

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"

	"ngblays-downloader/internal/core"
)

type anHandle struct {
	e       *anEngine
	ih      metainfo.Hash
	id      string
	dir     string
	gotInfo chan struct{}

	mu        sync.Mutex
	magnet    string     // tel qu'ajouté ; "" : construit à la demande
	name      string     // dn du magnet, avant les métadonnées
	trackers  [][]string // trackers du torrent, par groupe
	extra     []string   // trackers ajoutés par les réglages
	webseeds  []string
	peerAddrs []string // x.pe du magnet (premier chargement)

	info      *metainfo.Info // nil avant les métadonnées
	infoBytes []byte
	metaBytes []byte
	meta      *Meta
	spans     []fileSpan // place de chaque fichier de meta.Files dans le torrent

	wanted []bool
	mode   Mode
	t      *torrent.Torrent // nil : pas dans le client
	closed bool             // moteur fermé ou torrent retiré

	rxBase, txBase int64 // cumuls des chargements précédents (cette session)
	wastedBase     int64
	recheck        context.CancelFunc // vérification demandée en cours (Recheck) ; nil sinon
	done           []int64            // octets vérifiés par fichier, hors du client
	book           *peerBook
	peers          map[*torrent.PeerConn]peerSeen
	peersAt        time.Time
	lost           []LostPeer // connexions fermées, la plus ancienne d'abord (lost.go)
	lostTotal      int
}

type peerSeen struct {
	got, sent int64
	since     time.Time
}

// newHandle lit la source : métadonnées d'un .torrent, ou empreinte et trackers d'un magnet.
func (e *anEngine) newHandle(src Source) (*anHandle, error) {
	h := &anHandle{e: e, dir: src.Dir, gotInfo: make(chan struct{})}
	if len(src.Meta) > 0 {
		mi, err := metainfo.Load(bytes.NewReader(src.Meta))
		if err != nil {
			return nil, fmt.Errorf(".torrent illisible : %w", err)
		}
		info, err := mi.UnmarshalInfo()
		if err != nil {
			return nil, fmt.Errorf(".torrent illisible : %w", err)
		}
		if !info.HasV1() {
			return nil, errors.New("torrent BitTorrent v2 seul : pas pris en charge")
		}
		h.ih, h.trackers, h.webseeds = mi.HashInfoBytes(), mi.UpvertedAnnounceList().Clone(), mi.UrlList
		h.metaBytes = slices.Clone(src.Meta)
		h.setInfoLocked(&info, mi.InfoBytes)
	} else {
		spec, err := torrent.TorrentSpecFromMagnetUri(src.Magnet)
		if err != nil {
			return nil, fmt.Errorf("lien magnet illisible : %w", err)
		}
		if spec.InfoHash.IsZero() {
			return nil, errors.New("lien magnet BitTorrent v2 seul : pas pris en charge")
		}
		h.ih, h.magnet, h.name = spec.InfoHash, src.Magnet, spec.DisplayName
		h.webseeds, h.peerAddrs = spec.Webseeds, spec.PeerAddrs
		if tr := slices.DeleteFunc(slices.Clone(spec.Trackers[0]), func(s string) bool { return s == "" }); len(tr) > 0 {
			h.trackers = [][]string{tr}
		}
	}
	h.id = h.ih.HexString()
	if h.info != nil {
		h.done = h.e.fileDoneStored(h.ih, h.spans, h.info.NumPieces(), h.info.PieceLength, h.info.TotalLength())
	}
	return h, nil
}

// setInfoLocked : les métadonnées sont connues (.torrent, ou reçues des pairs).
func (h *anHandle) setInfoLocked(info *metainfo.Info, infoBytes []byte) {
	h.info, h.infoBytes = info, slices.Clone(infoBytes)
	m := &Meta{Name: info.BestName(), Size: info.TotalLength(), PieceLen: info.PieceLength, Pieces: info.NumPieces(),
		Private: info.Private != nil && *info.Private}
	h.spans = nil
	for _, f := range info.UpvertedFiles() {
		if strings.Contains(f.Attr, "p") { // fichier de remplissage (BEP 47) : ni montré ni écrit
			continue
		}
		m.Files = append(m.Files, MetaFile{Path: strings.Join(f.PathComponents(info), "/"), Size: f.Length})
		h.spans = append(h.spans, fileSpan{off: f.TorrentOffset, size: f.Length})
	}
	h.meta = m
	if h.metaBytes == nil {
		mi := metainfo.MetaInfo{InfoBytes: h.infoBytes, AnnounceList: h.trackers, UrlList: h.webseeds}
		if b, err := bencode.Marshal(mi); err == nil {
			h.metaBytes = b
		}
	}
	select {
	case <-h.gotInfo:
	default:
		close(h.gotInfo)
	}
}

func (h *anHandle) InfoHash() string         { return h.id }
func (h *anHandle) GotInfo() <-chan struct{} { return h.gotInfo }

func (h *anHandle) Magnet() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.magnet != "" {
		return h.magnet
	}
	m := metainfo.Magnet{InfoHash: h.ih}
	if h.meta != nil {
		m.DisplayName = h.meta.Name
	}
	for _, tier := range h.trackers {
		m.Trackers = append(m.Trackers, tier...)
	}
	return m.String()
}

func (h *anHandle) Meta() *Meta {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.meta
}

func (h *anHandle) MetaBytes() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.metaBytes
}

func (h *anHandle) AddTrackers(urls []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var added []string
	for _, u := range urls {
		if !slices.Contains(h.extra, u) {
			h.extra = append(h.extra, u)
			added = append(added, u)
		}
	}
	if h.t != nil && len(added) > 0 {
		h.t.AddTrackers([][]string{added})
	}
}

func (h *anHandle) SetFiles(wanted []bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.wanted = slices.Clone(wanted)
	h.applyFilesLocked()
}

// applyFilesLocked : priorités des fichiers dans le client. Sans elles, anacrolix ne demande rien
// (pas de DownloadAll) : un torrent qui reçoit ses métadonnées attend le choix du module.
func (h *anHandle) applyFilesLocked() {
	if h.t == nil || h.info == nil || h.wanted == nil {
		return
	}
	files := h.t.Files()
	if len(files) == 0 {
		return
	}
	i := 0
	for _, f := range files {
		if strings.Contains(f.FileInfo().Attr, "p") {
			continue
		}
		prio := torrent.PiecePriorityNone
		if i < len(h.wanted) && h.wanted[i] && h.mode == ModeDownload {
			prio = torrent.PiecePriorityNormal
		}
		f.SetPriority(prio)
		i++
	}
}

func (h *anHandle) SetMode(m Mode) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	if m != h.mode || (m != ModeStopped) != (h.t != nil) {
		h.e.jr.mode(h, m)
	}
	h.mode = m
	if m == ModeStopped {
		h.unloadLocked()
		return
	}
	if h.t == nil {
		if err := h.loadLocked(); err != nil {
			core.Log.Warnf("torrent %s : chargement : %v", h.id, err)
			return
		}
	}
	switch m {
	case ModeSeed:
		h.t.DisallowDataDownload()
		h.t.AllowDataUpload()
	case ModeCheck:
		h.t.DisallowDataDownload()
		h.t.DisallowDataUpload()
	default:
		h.t.AllowDataDownload()
		h.t.AllowDataUpload()
	}
	h.applyFilesLocked()
}

// Recheck lance la vérification de toutes les pièces, en tâche de fond : anacrolix relit chaque pièce
// sur le disque et met à jour la base des pièces vérifiées (fichiers effacés ou abîmés : pièces à
// retélécharger). Retirer le torrent du client l'interrompt.
func (h *anHandle) Recheck() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.closed:
		return errors.New("torrent retiré")
	case h.t == nil:
		return errors.New("torrent arrêté : pas de vérification possible")
	case h.info == nil || h.t.Info() == nil:
		return errors.New("métadonnées pas encore reçues : rien à vérifier")
	case h.recheck != nil:
		return nil // déjà en cours
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.recheck = cancel
	t := h.t
	go func() {
		err := t.VerifyDataContext(ctx)
		h.mu.Lock()
		defer h.mu.Unlock()
		if err != nil && ctx.Err() == nil {
			core.Log.Warnf("torrent %s : vérification : %v", h.id, err)
		}
		if h.t == t {
			h.recheck = nil
			if h.info != nil {
				h.done = h.fileDoneLocked()
			}
		}
		cancel()
	}()
	return nil
}

// loadLocked met le torrent dans le client.
func (h *anHandle) loadLocked() error {
	spec := &torrent.TorrentSpec{
		AddTorrentOpts: torrent.AddTorrentOpts{InfoHash: h.ih, Storage: h.e.storageFor(h.dir), InfoBytes: h.infoBytes},
		Trackers:       h.trackers, DisplayName: h.name, Webseeds: h.webseeds, PeerAddrs: h.peerAddrs,
	}
	if len(h.extra) > 0 {
		spec.Trackers = append(slices.Clone(h.trackers), h.extra)
	}
	t, _, err := h.e.cl.AddTorrentSpec(spec)
	if err != nil {
		return err
	}
	h.t, h.peerAddrs = t, nil
	h.peers, h.peersAt = nil, time.Time{}
	c := h.e.cfg
	h.book = newPeerBook(time.Now())
	h.book.retryBase, h.book.maxFails, h.book.lowReserve = c.RetryDelay, c.RetryMaxFails, c.LowReserve
	if h.info == nil {
		go h.waitInfo(t)
	}
	return nil
}

// waitInfo : métadonnées d'un magnet reçues des pairs (ou torrent retiré du client avant).
func (h *anHandle) waitInfo(t *torrent.Torrent) {
	select {
	case <-t.GotInfo():
	case <-t.Closed():
		return
	}
	mi := t.Metainfo()
	info := t.Info()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.t != t || h.info != nil || info == nil {
		return
	}
	h.setInfoLocked(info, mi.InfoBytes)
	h.done = make([]int64, len(h.spans))
	h.applyFilesLocked()
}

// unloadLocked retire le torrent du client en gardant ses cumuls et sa progression.
func (h *anHandle) unloadLocked() {
	t := h.t
	if t == nil {
		return
	}
	s := t.Stats()
	h.rxBase += s.BytesReadUsefulData.Int64()
	h.txBase += s.BytesWrittenData.Int64()
	h.wastedBase += s.BytesReadData.Int64() - s.BytesReadUsefulData.Int64()
	if h.recheck != nil {
		h.recheck()
		h.recheck = nil
	}
	if h.info != nil {
		h.done = h.fileDoneLocked()
	}
	h.t, h.book, h.peers = nil, nil, nil
	t.Drop()
}

// fileDoneLocked : octets vérifiés par fichier, d'après les pièces du client.
func (h *anHandle) fileDoneLocked() []int64 {
	var runs []pieceRun
	for _, r := range h.t.PieceStateRuns() {
		runs = append(runs, pieceRun{n: r.Length, complete: r.Ok && r.Complete})
	}
	return fileDone(h.spans, runs, h.info.PieceLength, h.info.TotalLength())
}

func (h *anHandle) Stats() HandleStats {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := HandleStats{Rx: h.rxBase, Tx: h.txBase, Wasted: h.wastedBase, Rechecking: h.recheck != nil}
	done := h.done
	if h.t != nil {
		g := h.t.Stats()
		s.Rx += g.BytesReadUsefulData.Int64()
		s.Tx += g.BytesWrittenData.Int64()
		s.Wasted += g.BytesReadData.Int64() - g.BytesReadUsefulData.Int64()
		s.Peers, s.Seeds, s.Known = g.ActivePeers, g.ConnectedSeeders, g.PendingPeers
		if h.info != nil && h.t.Info() != nil {
			runs := h.t.PieceStateRuns()
			s.Checking = s.Rechecking || slices.ContainsFunc(runs, func(r torrent.PieceStateRun) bool { return !r.Ok })
			done = h.fileDoneLocked()
		}
	}
	if h.meta != nil {
		for i, f := range h.meta.Files {
			if h.wanted == nil || (i < len(h.wanted) && h.wanted[i]) {
				s.Wanted += f.Size
				if i < len(done) {
					s.Done += done[i]
				}
			}
		}
	}
	return s
}

func (h *anHandle) FileDone() []int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.info == nil {
		return nil
	}
	if h.t != nil && h.t.Info() != nil {
		return h.fileDoneLocked()
	}
	return slices.Clone(h.done)
}

// relaunch : relance des pairs (peers.go), une fois par seconde, si le torrent est dans le client.
func (h *anHandle) relaunch(now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.t == nil || h.book == nil {
		return
	}
	h.book.update(now, h.t, h.t.PeerConns(), h.t.Stats().PendingPeers, h.e.cfg.Conns, true)
}

func peerSrc(s torrent.PeerSource) string {
	if s == torrent.PeerSourceUtHolepunch {
		return "holepunch"
	}
	return srcName(s)
}

// Peers : pairs connectés ; débits depuis l'appel précédent (le panneau relit chaque seconde ou
// deux), 0 au premier appel. Pas ceux d'anacrolix (PeerStats.DownloadRate…) : octets / durée
// d'attente, infinis ou NaN quand la durée est nulle, et un NaN envoyé à l'interface ferme l'appli
// (« json: unsupported value: NaN », erreur fatale de Wails, vu le 2026-12-22).
func (h *anHandle) Peers() []PeerInfo {
	h.mu.Lock()
	t := h.t
	h.mu.Unlock()
	if t == nil {
		return []PeerInfo{}
	}
	st := h.e.torrentStatus(h.id) // hors du verrou : prend celui du client
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.t != t {
		return []PeerInfo{}
	}
	now := time.Now()
	dt := now.Sub(h.peersAt).Seconds()
	fresh := h.peers != nil && dt > 0 && dt < 10
	prev := h.peers
	h.peers, h.peersAt = map[*torrent.PeerConn]peerSeen{}, now
	pieces := 0
	if h.info != nil {
		pieces = h.info.NumPieces()
	}
	conns := t.PeerConns()
	out := make([]PeerInfo, 0, len(conns))
	for _, c := range conns {
		ps := c.Stats()
		p := PeerInfo{Src: peerSrc(c.Discovery), UTP: isUTP(c.Network), Got: ps.BytesReadUsefulData.Int64(),
			Sent: ps.BytesWrittenData.Int64(), Have: -1}
		if c.RemoteAddr != nil {
			p.Addr = c.RemoteAddr.String()
		}
		if v, ok := c.PeerClientName.Load().(string); ok {
			p.Client = v
		}
		if pieces > 0 {
			p.Have = min(1, float64(ps.RemotePieceCount)/float64(pieces))
		}
		since := now
		if old, ok := prev[c]; ok {
			since = old.since
			if fresh {
				p.Down, p.Up = max(0, float64(p.Got-old.got)/dt), max(0, float64(p.Sent-old.sent)/dt)
			}
		}
		p.Since = now.Sub(since).Seconds()
		if st != nil && st.conns != nil {
			if cs, ok := st.conns.conns[p.Addr]; ok {
				p.Encrypted = encrypted(cs.Flags)
				if cs.Connected >= 0 {
					p.Since = cs.Connected
					since = now.Add(-time.Duration(cs.Connected * float64(time.Second)))
				}
			}
		}
		h.peers[c] = peerSeen{got: p.Got, sent: p.Sent, since: since}
		p.Down, p.Up, p.Have, p.Since = finite(p.Down, 0), finite(p.Up, 0), finite(p.Have, -1), finite(p.Since, 0)
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b PeerInfo) int { return cmp.Compare(b.Down, a.Down) })
	return out
}

// Trackers : ceux du torrent (par groupe) puis ceux des réglages (dernier groupe), avec l'état de
// leurs annonces quand le torrent est dans le client.
func (h *anHandle) Trackers() []TrackerRow {
	h.mu.Lock()
	loaded := h.t != nil
	tiers := slices.Clone(h.trackers)
	if len(h.extra) > 0 {
		tiers = append(tiers, slices.Clone(h.extra))
	}
	h.mu.Unlock()
	var st *torrentStatus
	if loaded {
		st = h.e.torrentStatus(h.id)
	}
	out := []TrackerRow{}
	seen := map[string]bool{}
	for tier, urls := range tiers {
		for _, u := range urls {
			if u == "" || seen[u] {
				continue
			}
			seen[u] = true
			r := TrackerRow{URL: u, Tier: tier, Status: "idle", Seeds: -1, Leechers: -1, Next: -1}
			if st != nil {
				if s, ok := st.trackers[u]; ok {
					switch {
					case s.err != "":
						r.Status, r.Error = "error", s.err
					case s.never:
						r.Status = "announcing"
					default:
						r.Status, r.Peers = "working", s.peers
					}
					r.Next = finite(s.next, -1)
				}
			}
			out = append(out, r)
		}
	}
	return out
}

// Drop retire le torrent du moteur. La base oublie ses pièces dans tous les cas : un nouvel ajout
// revérifie les fichiers, qui ont pu changer entre-temps.
func (h *anHandle) Drop(deleteData bool) error {
	h.mu.Lock()
	h.unloadLocked()
	h.closed = true
	info := h.info
	h.mu.Unlock()
	h.e.remove(h.id)
	err := h.e.forget(h.ih)
	if deleteData && info != nil {
		err = errors.Join(err, removeData(h.dir, info))
	}
	return err
}

// removeData efface les fichiers d'un torrent (et d'éventuels « .part »), puis ses dossiers restés vides.
// Rien hors de dir n'est touché.
func removeData(dir string, info *metainfo.Info) error {
	var errs []error
	dirs := map[string]bool{}
	for _, f := range info.UpvertedFiles() {
		p := filepath.Join(append([]string{dir}, f.PathComponents(info)...)...)
		if rel, err := filepath.Rel(dir, p); err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		for _, q := range []string{p, p + ".part"} {
			if err := os.Remove(q); err != nil && !os.IsNotExist(err) {
				errs = append(errs, err)
			}
		}
		for d := filepath.Dir(p); d != dir && strings.HasPrefix(d, dir); d = filepath.Dir(d) {
			dirs[d] = true
		}
	}
	// les plus profonds d'abord ; un dossier qui n'est pas vide reste
	list := make([]string, 0, len(dirs))
	for d := range dirs {
		list = append(list, d)
	}
	slices.SortFunc(list, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	for _, d := range list {
		os.Remove(d)
	}
	return errors.Join(errs...)
}
