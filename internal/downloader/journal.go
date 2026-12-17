package downloader

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"
)

// Journal de chaque téléchargement : <dossier>/<id>.jsonl, une ligne JSON par événement
// (connexion, coupure, reprise, partie prise, partage, raccord, synchronisation disque…).
//
// Priorité au débit : le moteur dépose l'événement dans une file sans jamais attendre ;
// file pleine = événement perdu (compté). Le niveau est filtré à la source : un niveau « info »
// ne fabrique même pas les lignes « debug ». Une goroutine écrit par lots (300 ms) en ajoutant
// au fichier (jamais réécrit, sauf pour le plafonner) et publie les nouvelles lignes à l'interface.

const (
	EventLog       = "downloader:log"
	journalBatch   = 300 * time.Millisecond
	journalMaxSize = 2 << 20 // au-delà, on ne garde que la dernière moitié
	journalRead    = 1000    // lignes renvoyées à l'interface
)

// Niveaux du journal (du plus grave au plus détaillé).
const (
	lvError = iota
	lvWarn
	lvInfo
	lvDebug
)

var lvNames = []string{"error", "warn", "info", "debug"}

func parseLv(s string) int {
	for i, n := range lvNames {
		if n == s {
			return i
		}
	}
	return lvInfo
}

// Entry est une ligne du journal.
type Entry struct {
	T time.Time `json:"t"`
	L string    `json:"l" enum:"error,warn,info,debug"`
	C int       `json:"c,omitempty" doc:"Numéro de connexion (1…), absent si l'événement concerne tout le téléchargement"`
	M string    `json:"m"`
}

// LogEvent est la charge utile de downloader:log : les nouvelles lignes, par téléchargement.
type LogEvent struct {
	Entries map[string][]Entry `json:"entries"`
}

type jline struct {
	id string
	e  Entry
}

type journal struct {
	ch      chan jline
	level   atomic.Int32 // -1 : désactivé
	dir     atomic.Pointer[string]
	dropped atomic.Int64
	emit    func(LogEvent)
}

func newJournal() *journal {
	j := &journal{ch: make(chan jline, 8192)}
	j.level.Store(-1)
	empty := ""
	j.dir.Store(&empty)
	return j
}

func (j *journal) configure(on bool, level, dir string) {
	lv := int32(parseLv(level))
	if !on {
		lv = -1
	}
	j.level.Store(lv)
	j.dir.Store(&dir)
}

func (j *journal) enabled(lv int) bool { return j != nil && int32(lv) <= j.level.Load() }

func (j *journal) add(id string, lv, conn int, msg string) {
	select {
	case j.ch <- jline{id, Entry{T: time.Now(), L: lvNames[lv], C: conn, M: msg}}:
	default:
		j.dropped.Add(1)
	}
}

func (j *journal) path(id string) string {
	d := *j.dir.Load()
	if d == "" {
		return ""
	}
	return filepath.Join(d, id+".jsonl")
}

// run écrit par lots jusqu'à l'arrêt de l'appli (puis vide la file).
func (j *journal) run(stop <-chan struct{}) {
	t := time.NewTicker(journalBatch)
	defer t.Stop()
	batch := map[string][]Entry{}
	flush := func() {
		if n := j.dropped.Swap(0); n > 0 {
			for id := range batch {
				batch[id] = append(batch[id], Entry{T: time.Now(), L: "warn", M: strconv.FormatInt(n, 10) + " ligne(s) perdue(s) : journal trop lent"})
				break
			}
		}
		if len(batch) == 0 {
			return
		}
		for id, es := range batch {
			j.write(id, es)
		}
		if j.emit != nil {
			j.emit(LogEvent{Entries: batch})
		}
		batch = map[string][]Entry{}
	}
	for {
		select {
		case l := <-j.ch:
			batch[l.id] = append(batch[l.id], l.e)
		case <-t.C:
			flush()
		case <-stop:
			for len(j.ch) > 0 {
				l := <-j.ch
				batch[l.id] = append(batch[l.id], l.e)
			}
			flush()
			return
		}
	}
}

// write ajoute au fichier (ouvert puis refermé : Windows peut ainsi le supprimer à tout moment).
func (j *journal) write(id string, es []Entry) {
	p := j.path(id)
	if p == "" {
		return
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, e := range es {
		enc.Encode(e)
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	f.Write(buf.Bytes())
	st, _ := f.Stat()
	f.Close()
	if st != nil && st.Size() > journalMaxSize {
		trimFile(p, journalMaxSize/2)
	}
}

// trimFile ne garde que les derniers keep octets, à partir d'un début de ligne.
func trimFile(p string, keep int64) {
	b, err := tail(p, keep)
	if err != nil {
		return
	}
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		b = b[i+1:]
	}
	os.WriteFile(p, b, 0o644)
}

func tail(p string, n int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	off := max(0, st.Size()-n)
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil, err
	}
	return io.ReadAll(f)
}

// read renvoie les dernières lignes du journal d'un téléchargement.
func (j *journal) read(id string, limit int) []Entry {
	p := j.path(id)
	out := []Entry{}
	if p == "" {
		return out
	}
	b, err := tail(p, 512<<10)
	if err != nil {
		return out
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func (j *journal) remove(id string) {
	if p := j.path(id); p != "" {
		os.Remove(p)
	}
}
