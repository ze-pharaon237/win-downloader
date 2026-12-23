package downloader

import (
	"database/sql"
	"strconv"
	"sync/atomic"
	"time"

	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/store"
)

// Journal de chaque téléchargement : table download_log de data.db, une ligne par événement
// (connexion, coupure, reprise, partie prise, partage, raccord, synchronisation disque…).
// Il est affiché dans l'appli et supprimé avec le téléchargement.
//
// Priorité au débit : le moteur dépose l'événement dans une file sans jamais attendre ;
// file pleine = événement perdu (compté). Le niveau est filtré à la source : un niveau « info »
// ne fabrique même pas les lignes « debug ». Une goroutine écrit par lots (300 ms), une
// transaction par lot, et publie les nouvelles lignes à l'interface.

const (
	EventLog     = "downloader:log"
	journalBatch = 300 * time.Millisecond
	journalKeep  = 5000 // lignes gardées par téléchargement
	journalRead  = 1000 // lignes renvoyées à l'interface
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
	db      *store.DB    // nil : rien n'est gardé (tests)
	dropped atomic.Int64
	emit    func(LogEvent)
}

func newJournal(db *store.DB) *journal {
	j := &journal{ch: make(chan jline, 8192), db: db}
	j.level.Store(-1)
	return j
}

func (j *journal) configure(on bool, level string) {
	lv := int32(parseLv(level))
	if !on {
		lv = -1
	}
	j.level.Store(lv)
}

func (j *journal) enabled(lv int) bool { return j != nil && int32(lv) <= j.level.Load() }

func (j *journal) add(id string, lv, conn int, msg string) {
	select {
	case j.ch <- jline{id, Entry{T: time.Now(), L: lvNames[lv], C: conn, M: msg}}:
	default:
		j.dropped.Add(1)
	}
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
		j.write(batch)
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

// write ajoute un lot (une transaction) et ne garde que les journalKeep dernières lignes des
// téléchargements concernés.
func (j *journal) write(batch map[string][]Entry) {
	if j.db == nil {
		return
	}
	err := j.db.Tx(func(tx *sql.Tx) error {
		for id, es := range batch {
			for _, e := range es {
				if _, err := tx.Exec("INSERT INTO download_log(download_id, t, level, conn, msg) VALUES (?, ?, ?, ?, ?)",
					id, e.T.Format(time.RFC3339Nano), e.L, e.C, e.M); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(`DELETE FROM download_log WHERE download_id = ?1 AND id <=
				(SELECT id FROM download_log WHERE download_id = ?1 ORDER BY id DESC LIMIT 1 OFFSET ?2)`, id, journalKeep); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		core.Log.Warnf("journal des téléchargements : %v", err)
	}
}

// read renvoie les dernières lignes du journal d'un téléchargement, de la plus ancienne à la plus récente.
func (j *journal) read(id string, limit int) []Entry {
	out := []Entry{}
	if j.db == nil {
		return out
	}
	rows, err := j.db.Query("SELECT t, level, conn, msg FROM download_log WHERE download_id = ? ORDER BY id DESC LIMIT ?", id, limit)
	if err != nil {
		core.Log.Warnf("journal des téléchargements : %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var e Entry
		var t string
		if rows.Scan(&t, &e.L, &e.C, &e.M) == nil {
			e.T, _ = time.Parse(time.RFC3339Nano, t)
			out = append(out, e)
		}
	}
	for a, b := 0, len(out)-1; a < b; a, b = a+1, b-1 {
		out[a], out[b] = out[b], out[a]
	}
	return out
}

func (j *journal) remove(id string) {
	if j.db == nil {
		return
	}
	if _, err := j.db.Exec("DELETE FROM download_log WHERE download_id = ?", id); err != nil {
		core.Log.Warnf("journal des téléchargements : %v", err)
	}
}
