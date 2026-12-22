package torrent

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
)

// Faux moteur pour les tests du module : pas de réseau. Un « .torrent » est ici du JSON
// ({"hash", "name", "private", "files"}) ; un magnet n'a ses métadonnées qu'après giveInfo.

type fakeEngine struct {
	mu       sync.Mutex
	handles  map[string]*fakeHandle
	catalog  map[string]fakeMeta // métadonnées connues, servies aux magnets par giveInfo
	upLimit  int64
	closed   bool
	adds     []Source
	failNext error
}

type fakeMeta struct {
	Hash    string     `json:"hash"`
	Name    string     `json:"name"`
	Private bool       `json:"private"`
	Files   []MetaFile `json:"files"`
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{handles: map[string]*fakeHandle{}, catalog: map[string]fakeMeta{}}
}

func fakeTorrent(hash, name string, private bool, sizes ...int64) []byte {
	m := fakeMeta{Hash: hash, Name: name, Private: private}
	for i, s := range sizes {
		m.Files = append(m.Files, MetaFile{Path: name + "/f" + string(rune('0'+i)), Size: s})
	}
	b, _ := json.Marshal(m)
	return b
}

var btih = regexp.MustCompile(`btih:([0-9a-fA-F]{40})`)

func (e *fakeEngine) Add(src Source) (Handle, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.failNext; err != nil {
		e.failNext = nil
		return nil, false, err
	}
	e.adds = append(e.adds, src)
	var hash string
	var meta *fakeMeta
	if len(src.Meta) > 0 {
		var fm fakeMeta
		if err := json.Unmarshal(src.Meta, &fm); err != nil || fm.Hash == "" {
			return nil, false, errors.New("faux .torrent illisible")
		}
		hash, meta = fm.Hash, &fm
	} else {
		mm := btih.FindStringSubmatch(src.Magnet)
		if mm == nil {
			return nil, false, errors.New("magnet sans btih")
		}
		hash = strings.ToLower(mm[1])
	}
	if h := e.handles[hash]; h != nil {
		return h, false, nil
	}
	h := &fakeHandle{e: e, hash: hash, gotInfo: make(chan struct{})}
	if meta != nil {
		h.setMeta(*meta)
	}
	e.handles[hash] = h
	return h, true, nil
}

func (e *fakeEngine) SetUpLimit(bps int64) { e.mu.Lock(); e.upLimit = bps; e.mu.Unlock() }
func (e *fakeEngine) Close() error         { e.mu.Lock(); e.closed = true; e.mu.Unlock(); return nil }

func (e *fakeEngine) get(hash string) *fakeHandle {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.handles[hash]
}

// giveInfo : les métadonnées d'un magnet arrivent.
func (e *fakeEngine) giveInfo(hash string, m fakeMeta) {
	e.get(hash).setMeta(m)
}

type fakeHandle struct {
	e       *fakeEngine
	hash    string
	gotInfo chan struct{}

	mu       sync.Mutex
	meta     *Meta
	raw      []byte
	wanted   []bool
	done     []int64
	mode     Mode
	modes    []Mode
	trackers []string
	st       HandleStats
	peerRows []PeerInfo
	lostRows []LostPeer
	dropped  bool
	deleted  bool
}

func (h *fakeHandle) setMeta(fm fakeMeta) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := &Meta{Name: fm.Name, Private: fm.Private, Files: fm.Files, PieceLen: 1 << 20}
	for _, f := range fm.Files {
		m.Size += f.Size
	}
	h.meta, h.done = m, make([]int64, len(fm.Files))
	h.raw, _ = json.Marshal(fm)
	close(h.gotInfo)
}

func (h *fakeHandle) InfoHash() string         { return h.hash }
func (h *fakeHandle) Magnet() string           { return "magnet:?xt=urn:btih:" + h.hash }
func (h *fakeHandle) GotInfo() <-chan struct{} { return h.gotInfo }
func (h *fakeHandle) Meta() *Meta              { h.mu.Lock(); defer h.mu.Unlock(); return h.meta }
func (h *fakeHandle) MetaBytes() []byte        { h.mu.Lock(); defer h.mu.Unlock(); return h.raw }
func (h *fakeHandle) AddTrackers(urls []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, u := range urls {
		if !strings.Contains(strings.Join(h.trackers, " "), u) {
			h.trackers = append(h.trackers, u)
		}
	}
}
func (h *fakeHandle) SetFiles(w []bool) { h.mu.Lock(); h.wanted = w; h.mu.Unlock() }
func (h *fakeHandle) SetMode(m Mode) {
	h.mu.Lock()
	h.mode, h.modes = m, append(h.modes, m)
	h.mu.Unlock()
}

// Recheck : st.Rechecking jusqu'à ce que le test le remette à faux (refusé à l'arrêt ou sans métadonnées).
func (h *fakeHandle) Recheck() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.mode == ModeStopped || h.meta == nil {
		return errors.New("pas de vérification possible")
	}
	h.st.Rechecking, h.st.Checking = true, true
	return nil
}

func (h *fakeHandle) FileDone() []int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.meta == nil {
		return nil
	}
	return append([]int64(nil), h.done...)
}

// Stats : Done et Wanted calculés d'après les fichiers choisis.
func (h *fakeHandle) Stats() HandleStats {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.st
	s.Done, s.Wanted = 0, 0
	if h.meta != nil {
		for i, f := range h.meta.Files {
			if h.wanted == nil || h.wanted[i] {
				s.Wanted += f.Size
				s.Done += h.done[i]
			}
		}
	}
	return s
}

func (h *fakeHandle) Peers() []PeerInfo {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]PeerInfo(nil), h.peerRows...)
}

func (h *fakeHandle) Lost() LostList {
	h.mu.Lock()
	defer h.mu.Unlock()
	return LostList{Total: len(h.lostRows), Peers: append([]LostPeer(nil), h.lostRows...)}
}

func (h *fakeHandle) Trackers() []TrackerRow {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]TrackerRow, len(h.trackers))
	for i, u := range h.trackers {
		out[i] = TrackerRow{URL: u, Status: "idle", Seeds: -1, Leechers: -1, Next: -1}
	}
	return out
}

func (h *fakeHandle) Drop(del bool) error {
	h.mu.Lock()
	h.dropped, h.deleted = true, del
	h.mu.Unlock()
	h.e.mu.Lock()
	delete(h.e.handles, h.hash)
	h.e.mu.Unlock()
	return nil
}

// finish : tous les fichiers sont téléchargés.
func (h *fakeHandle) finish() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, f := range h.meta.Files {
		h.done[i] = f.Size
	}
}

func (h *fakeHandle) set(f func(*HandleStats)) { h.mu.Lock(); f(&h.st); h.mu.Unlock() }
func (h *fakeHandle) curMode() Mode            { h.mu.Lock(); defer h.mu.Unlock(); return h.mode }
func (h *fakeHandle) curTrackers() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.trackers...)
}
