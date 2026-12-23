package downloader

// Persistance de la liste des téléchargements dans data.db (tables downloads et segments, voir
// internal/store).
//
// Règle de sûreté : on relève les positions, PUIS on force l'écriture du fichier partiel sur le
// disque (Sync), PUIS on enregistre les positions relevées. Une position enregistrée ne dépasse
// donc jamais des données réellement sur le disque, même après une coupure de courant : la base
// peut perdre ses dernières transactions (synchronous=NORMAL), mais une position perdue est une
// position plus ancienne, donc plus petite. À la reprise, le raccord est en plus vérifié auprès du
// serveur (voir checkSeams).
//
// Seules les lignes qui ont changé depuis le dernier enregistrement sont écrites (savedRow), dans
// une seule transaction.

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"ngblays-downloader/internal/store"
)

type segRecord struct {
	Start int64 `json:"start"`
	Pos   int64 `json:"pos"`
	End   int64 `json:"end"`
	Conn  int   `json:"conn"`
	Done  bool  `json:"done"`
}

type record struct {
	ID           string      `json:"id"`
	URL          string      `json:"url"`
	Name         string      `json:"name"`
	Path         string      `json:"path"`
	Part         string      `json:"part"`
	Dir          string      `json:"dir"`
	TempDir      string      `json:"tempDir"`
	Connections  int         `json:"connections"`
	Parts        int         `json:"parts"`
	Size         int64       `json:"size"`
	Ranges       bool        `json:"ranges"`
	ETag         string      `json:"etag,omitempty"`
	LastModified string      `json:"lastModified,omitempty"`
	ContentType  string      `json:"contentType,omitempty"`
	State        State       `json:"state"`
	Error        string      `json:"error,omitempty"`
	ErrorKind    ErrKind     `json:"errorKind,omitempty"`
	Notice       string      `json:"notice,omitempty"`
	IfExists     string      `json:"ifExists,omitempty"`
	Torrent      string      `json:"torrent,omitempty"`
	TorrentID    string      `json:"torrentId,omitempty"`
	SHA256       string      `json:"sha256,omitempty"`
	Splits       int         `json:"splits"`
	Drops        int         `json:"drops"`
	Elapsed      float64     `json:"elapsed"`
	Created      time.Time   `json:"created"`
	Finished     time.Time   `json:"finished,omitzero"`
	LimitMBps    int         `json:"limitMBps,omitempty"`
	Interrupted  bool        `json:"interrupted,omitempty"`
	Segments     []segRecord `json:"segments,omitempty"` // table segments (vide dans la colonne record)
}

// record relève l'état sous verrou. Pendant un transfert, les positions sont celles de la dernière
// écriture forcée sur le disque (voir syncIfDue) : jamais au-delà de ce qui est garanti écrit.
func (d *Download) record() record {
	d.mu.Lock()
	defer d.mu.Unlock()
	r := record{ID: d.ID, URL: d.url, Name: d.name, Path: d.path, Part: d.part, Dir: d.dir, TempDir: d.tempDir,
		Connections: d.nconn, Parts: d.nparts, Size: d.size, Ranges: d.ranges, ETag: d.etag, LastModified: d.lastMod,
		ContentType: d.ctype, State: d.state, Error: d.err, ErrorKind: d.kind, Notice: d.notice, IfExists: d.ifExists, SHA256: d.sha,
		Torrent: d.torrent, TorrentID: d.torrentID,
		Splits: d.splits, Drops: d.drops, Elapsed: d.elapsed, Created: d.created, Finished: d.finished,
		LimitMBps: d.limitMBps, Interrupted: d.interrupted}
	if !d.started.IsZero() {
		r.Elapsed += time.Since(d.started).Seconds()
	}
	if d.file != nil && d.synced != nil {
		r.Segments = append([]segRecord(nil), d.synced...)
	} else {
		r.Segments = d.segRecordsLocked()
	}
	return r
}

func fromRecord(r record) *Download {
	d := &Download{ID: r.ID, url: r.URL, name: r.Name, path: r.Path, part: r.Part, dir: r.Dir, tempDir: r.TempDir,
		nconn: r.Connections, nparts: r.Parts, size: r.Size, ranges: r.Ranges, etag: r.ETag, lastMod: r.LastModified,
		ctype: r.ContentType, state: r.State, err: r.Error, kind: r.ErrorKind, notice: r.Notice, ifExists: r.IfExists, sha: r.SHA256,
		torrent: r.Torrent, torrentID: r.TorrentID,
		splits: r.Splits, drops: r.Drops, elapsed: r.Elapsed, created: r.Created, finished: r.Finished,
		limitMBps: r.LimitMBps, interrupted: r.Interrupted}
	d.lim.set(int64(r.LimitMBps) * 1e6)
	for _, s := range r.Segments {
		g := &segment{start: s.Start, end: s.End, conn: s.Conn, done: s.Done}
		g.pos.Store(s.Pos)
		d.segs = append(d.segs, g)
	}
	switch {
	case r.State == Queued:
		d.state, d.interrupted = Paused, true // repris au démarrage si Réglages → Système le demande
	case r.State.active():
		d.state, d.interrupted = Paused, true
		d.notice = "Interrompu : l'appli s'est fermée brutalement"
	}
	return d
}

// savedRow : ce qui est en base pour un téléchargement (comparé au prochain enregistrement).
type savedRow struct {
	pos  int
	rec  string // record sans les segments, en JSON
	segs string // segments, en JSON
}

// rowOf : la forme enregistrée d'un record.
func rowOf(pos int, r record) (savedRow, []segRecord) {
	segs := r.Segments
	r.Segments = nil
	b, _ := json.Marshal(r)
	sb, _ := json.Marshal(segs)
	return savedRow{pos: pos, rec: string(b), segs: string(sb)}, segs
}

// loadList relit la liste, dans l'ordre, avec la forme enregistrée de chaque ligne.
func loadList(db *store.DB) ([]*Download, map[string]savedRow, error) {
	saved := map[string]savedRow{}
	if db == nil {
		return nil, saved, nil
	}
	recs, err := readRecords(db)
	if err != nil {
		return nil, saved, err
	}
	out := make([]*Download, 0, len(recs))
	for i, r := range recs {
		saved[r.ID], _ = rowOf(i, r)
		out = append(out, fromRecord(r))
	}
	return out, saved, nil
}

func readRecords(db *store.DB) ([]record, error) {
	rows, err := db.Query("SELECT id, record FROM downloads ORDER BY pos")
	if err != nil {
		return nil, fmt.Errorf("liste des téléchargements : %w", err)
	}
	var recs []record
	idx := map[string]int{}
	for rows.Next() {
		var id, js string
		if err := rows.Scan(&id, &js); err != nil {
			rows.Close()
			return nil, err
		}
		var r record
		if err := json.Unmarshal([]byte(js), &r); err != nil {
			rows.Close()
			return nil, fmt.Errorf("téléchargement %s illisible : %w", id, err)
		}
		r.ID = id
		idx[id] = len(recs)
		recs = append(recs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = db.Query(`SELECT download_id, start, pos, "end", conn, done FROM segments ORDER BY download_id, n`)
	if err != nil {
		return nil, fmt.Errorf("segments : %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var g segRecord
		if err := rows.Scan(&id, &g.Start, &g.Pos, &g.End, &g.Conn, &g.Done); err != nil {
			return nil, err
		}
		if i, ok := idx[id]; ok {
			recs[i].Segments = append(recs[i].Segments, g)
		}
	}
	return recs, rows.Err()
}

// writeList enregistre ce qui a changé depuis saved (mis à jour si la transaction réussit). Une
// ligne absente de recs n'est supprimée que si elle avait été enregistrée ici : les lignes ajoutées
// par l'import des anciennes données (legacy.go) ne sont pas touchées avant d'être rechargées.
func writeList(db *store.DB, saved map[string]savedRow, recs []record) error {
	type change struct {
		row  savedRow
		segs []segRecord
		id   string
		recW bool
		segW bool
	}
	var changes []change
	keep := make(map[string]bool, len(recs))
	for i, r := range recs {
		keep[r.ID] = true
		row, segs := rowOf(i, r)
		old, ok := saved[r.ID]
		c := change{row: row, segs: segs, id: r.ID, recW: !ok || old.rec != row.rec || old.pos != row.pos, segW: !ok || old.segs != row.segs}
		if c.recW || c.segW {
			changes = append(changes, c)
		}
	}
	var gone []string
	for id := range saved {
		if !keep[id] {
			gone = append(gone, id)
		}
	}
	if len(changes) == 0 && len(gone) == 0 {
		return nil
	}
	err := db.Tx(func(tx *sql.Tx) error {
		for _, id := range gone {
			if _, err := tx.Exec("DELETE FROM downloads WHERE id = ?", id); err != nil { // segments : ON DELETE CASCADE
				return err
			}
		}
		for _, c := range changes {
			if c.recW {
				if _, err := tx.Exec(`INSERT INTO downloads(id, pos, record) VALUES (?, ?, ?)
					ON CONFLICT(id) DO UPDATE SET pos = excluded.pos, record = excluded.record`, c.id, c.row.pos, c.row.rec); err != nil {
					return err
				}
			}
			if c.segW {
				if err := writeSegments(tx, c.id, c.segs); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("enregistrement de la liste : %w", err)
	}
	for _, id := range gone {
		delete(saved, id)
	}
	for _, c := range changes {
		saved[c.id] = c.row
	}
	return nil
}

func writeSegments(tx *sql.Tx, id string, segs []segRecord) error {
	if _, err := tx.Exec("DELETE FROM segments WHERE download_id = ?", id); err != nil {
		return err
	}
	for n, g := range segs {
		if _, err := tx.Exec(`INSERT INTO segments(download_id, n, start, pos, "end", conn, done) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, n, g.Start, g.Pos, g.End, g.Conn, g.Done); err != nil {
			return err
		}
	}
	return nil
}
