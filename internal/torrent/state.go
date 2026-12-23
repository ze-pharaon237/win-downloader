package torrent

// Persistance de la liste des torrents dans data.db (internal/store) :
//
//	torrents       la liste, dans l'ordre de la file (record : l'état en JSON)
//	torrent_meta   le .torrent de chaque torrent, pour qu'un magnet repris ne recherche pas ses
//	               métadonnées (et pour « Enregistrer le .torrent »)
//
// Les pièces vérifiées sont dans la même base (table pieces, pieces.go).
// Seules les lignes qui ont changé depuis le dernier enregistrement sont écrites (savedRow).

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"ngblays-downloader/internal/store"
)

type record struct {
	ID        string    `json:"id"`
	Magnet    string    `json:"magnet"`
	Name      string    `json:"name"`
	Dir       string    `json:"dir"`
	Added     time.Time `json:"added"`
	Wanted    []bool    `json:"wanted,omitempty"` // absent : tous les fichiers
	Chosen    bool      `json:"chosen"`           // fichiers choisis (sinon le torrent attend ce choix)
	Paused    bool      `json:"paused"`
	Rx        int64     `json:"rx"` // octets reçus, toutes sessions
	Tx        int64     `json:"tx"` // octets envoyés, toutes sessions
	Completed time.Time `json:"completed,omitzero"`
	SeedDone  bool      `json:"seedDone,omitempty"` // ratio atteint : le seed ne repart pas tout seul
	// panneau Général, toutes sessions
	Wasted     int64     `json:"wasted,omitempty"`  // octets reçus inutiles
	DownSec    float64   `json:"downSec,omitempty"` // temps passé à télécharger
	SeedSec    float64   `json:"seedSec,omitempty"` // temps passé en seed
	LastActive time.Time `json:"lastActive,omitzero"`
	MaxDown    float64   `json:"maxDown,omitempty"` // meilleur débit de réception (moyenne sur 3 s)
}

// savedRow : ce qui est en base pour un torrent (comparé au prochain enregistrement).
type savedRow struct {
	pos int
	rec string
}

func rowOf(pos int, r record) savedRow {
	b, _ := json.Marshal(r)
	return savedRow{pos: pos, rec: string(b)}
}

// readRecords relit la liste, dans l'ordre.
func readRecords(db *store.DB) ([]record, error) {
	rows, err := db.Query("SELECT id, record FROM torrents ORDER BY pos")
	if err != nil {
		return nil, fmt.Errorf("liste des torrents : %w", err)
	}
	defer rows.Close()
	var out []record
	for rows.Next() {
		var id, js string
		if err := rows.Scan(&id, &js); err != nil {
			return nil, err
		}
		var r record
		if err := json.Unmarshal([]byte(js), &r); err != nil {
			return nil, fmt.Errorf("torrent %s illisible : %w", id, err)
		}
		r.ID = id
		out = append(out, r)
	}
	return out, rows.Err()
}

// writeList enregistre ce qui a changé depuis saved (mis à jour si la transaction réussit). Une
// ligne absente de recs n'est supprimée (avec son .torrent) que si elle avait été enregistrée ici :
// les torrents ajoutés par l'import des anciennes données ne sont pas touchés avant d'être rechargés.
func writeList(db *store.DB, saved map[string]savedRow, recs []record) error {
	rows := make(map[string]savedRow, len(recs))
	var changed []string
	for i, r := range recs {
		row := rowOf(i, r)
		rows[r.ID] = row
		if old, ok := saved[r.ID]; !ok || old != row {
			changed = append(changed, r.ID)
		}
	}
	var gone []string
	for id := range saved {
		if _, ok := rows[id]; !ok {
			gone = append(gone, id)
		}
	}
	if len(changed) == 0 && len(gone) == 0 {
		return nil
	}
	err := db.Tx(func(tx *sql.Tx) error {
		for _, id := range gone {
			if _, err := tx.Exec("DELETE FROM torrents WHERE id = ?", id); err != nil {
				return err
			}
			if _, err := tx.Exec("DELETE FROM torrent_meta WHERE id = ?", id); err != nil {
				return err
			}
		}
		for _, id := range changed {
			if _, err := tx.Exec(`INSERT INTO torrents(id, pos, record) VALUES (?, ?, ?)
				ON CONFLICT(id) DO UPDATE SET pos = excluded.pos, record = excluded.record`, id, rows[id].pos, rows[id].rec); err != nil {
				return err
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
	for _, id := range changed {
		saved[id] = rows[id]
	}
	return nil
}

// readMeta : le .torrent gardé d'un torrent (nil : pas encore reçu).
func readMeta(db *store.DB, id string) ([]byte, error) {
	var b []byte
	err := db.QueryRow("SELECT torrent FROM torrent_meta WHERE id = ?", id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// writeMeta garde le .torrent d'un torrent (écrit une fois : jamais remplacé).
func writeMeta(db *store.DB, id string, b []byte) error {
	_, err := db.Exec("INSERT OR IGNORE INTO torrent_meta(id, torrent) VALUES (?, ?)", id, b)
	return err
}
