package torrent

// Import des données des versions 2.1 et antérieures, rangées dans <exe>\torrents\ :
//
//	torrents.json          la liste
//	meta\<empreinte>.torrent
//	trackerlist.json       copie des listes de trackers (ancien format : une seule liste)
//	.torrent.bolt.db       pièces vérifiées (base bolt d'anacrolix)
//	journaux\              journaux détaillés du moteur (mode Dev) : déplacés dans logs\
//
// Appelé une fois, au premier démarrage d'une version qui utilise data.db (internal/legacy). Le
// dossier est supprimé après un import réussi. Ce qui est déjà en base est gardé tel quel, ce qui
// permet de relancer un import interrompu.

import (
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.etcd.io/bbolt"

	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/store"
)

const legacyBolt = ".torrent.bolt.db"

// legacyFile : format de torrents.json.
type legacyFile struct {
	Version  int      `json:"version"`
	Torrents []record `json:"torrents"`
}

// HasLegacy : l'ancien dossier des torrents existe.
func HasLegacy(dir string) bool {
	st, err := os.Stat(dir)
	return err == nil && st.IsDir()
}

// ImportLegacy écrit en base le contenu de l'ancien dossier dir, déplace les journaux du moteur dans
// logsDir, puis supprime dir. Renvoie le nombre de torrents ajoutés. Les pièces vérifiées sont
// reprises si la base bolt s'ouvre (sinon les torrents revérifient leurs fichiers au chargement).
func ImportLegacy(db *store.DB, dir, logsDir string) (int, error) {
	if !HasLegacy(dir) {
		return 0, nil
	}
	recs, err := readLegacyList(filepath.Join(dir, "torrents.json"))
	if err != nil {
		return 0, err
	}
	metas, _ := filepath.Glob(filepath.Join(dir, "meta", "*.torrent"))
	lists := readLegacyTrackerLists(filepath.Join(dir, "trackerlist.json"))
	added := 0
	err = db.Tx(func(tx *sql.Tx) error {
		var pos int
		if err := tx.QueryRow("SELECT coalesce(max(pos) + 1, 0) FROM torrents").Scan(&pos); err != nil {
			return err
		}
		for _, r := range recs {
			if r.ID == "" {
				continue
			}
			js, _ := json.Marshal(r)
			res, err := tx.Exec("INSERT OR IGNORE INTO torrents(id, pos, record) VALUES (?, ?, ?)", r.ID, pos, string(js))
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				pos++
				added++
			}
		}
		for _, p := range metas {
			b, err := os.ReadFile(p)
			if err != nil || len(b) == 0 {
				continue
			}
			id := strings.TrimSuffix(filepath.Base(p), ".torrent")
			if _, err := tx.Exec("INSERT OR IGNORE INTO torrent_meta(id, torrent) VALUES (?, ?)", id, b); err != nil {
				return err
			}
		}
		for _, l := range lists {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO tracker_lists(url, trackers, fetched_at, tried_at, error) VALUES (?, ?, ?, ?, ?)`,
				l.URL, strings.Join(l.Trackers, "\n"), l.FetchedAt, l.TriedAt, l.Error); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("import de %s : %w", dir, err)
	}
	if err := importLegacyPieces(db, filepath.Join(dir, legacyBolt)); err != nil {
		core.Log.Warnf("import des pièces vérifiées (%s) : %v ; les torrents revérifieront leurs fichiers", legacyBolt, err)
	}
	moveLegacyJournals(filepath.Join(dir, "journaux"), logsDir)
	if err := os.RemoveAll(dir); err != nil {
		core.Log.Warnf("ancien dossier des torrents %s : %v", dir, err)
	}
	return added, nil
}

func readLegacyList(path string) ([]record, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f legacyFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s illisible : %w", path, err)
	}
	return f.Torrents, nil
}

// readLegacyTrackerLists lit trackerlist.json, dans ses deux formats (une liste, ou {"lists": […]}).
func readLegacyTrackerLists(path string) []TrackerList {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var saved TrackerLists
	if json.Unmarshal(b, &saved) == nil && saved.Lists == nil {
		var one TrackerList
		if json.Unmarshal(b, &one) == nil && one.URL != "" {
			saved.Lists = []TrackerList{one}
		}
	}
	out := saved.Lists[:0]
	for _, l := range saved.Lists {
		if l.URL != "" {
			out = append(out, l)
		}
	}
	return out
}

// importLegacyPieces reprend la base bolt d'anacrolix : bucket « completion », un sous-bucket par
// empreinte (20 octets), une clé par pièce (index sur 4 octets, grand-boutien), valeur « c » ou « i ».
func importLegacyPieces(db *store.DB, path string) error {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	bdb, err := bbolt.Open(path, 0o600, &bbolt.Options{ReadOnly: true, Timeout: time.Second})
	if err != nil {
		return err
	}
	defer bdb.Close()
	return bdb.View(func(btx *bbolt.Tx) error {
		cb := btx.Bucket([]byte("completion"))
		if cb == nil {
			return nil
		}
		return db.Tx(func(tx *sql.Tx) error {
			st, err := tx.Prepare("INSERT OR IGNORE INTO pieces(infohash, piece, complete) VALUES (?, ?, ?)")
			if err != nil {
				return err
			}
			defer st.Close()
			return cb.ForEach(func(ih, v []byte) error {
				b := cb.Bucket(ih)
				if v != nil || b == nil || len(ih) != 20 {
					return nil
				}
				h := hex.EncodeToString(ih)
				return b.ForEach(func(k, v []byte) error {
					if len(k) != 4 || (string(v) != "c" && string(v) != "i") {
						return nil
					}
					_, err := st.Exec(h, binary.BigEndian.Uint32(k), string(v) == "c")
					return err
				})
			})
		})
	})
}

// moveLegacyJournals déplace les journaux détaillés du moteur dans logs\ (rien si le dossier n'existe pas).
func moveLegacyJournals(from, to string) {
	files, _ := filepath.Glob(filepath.Join(from, "torrents-*"))
	if len(files) == 0 {
		return
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		core.Log.Warnf("journaux du moteur : %v", err)
		return
	}
	for _, f := range files {
		if err := os.Rename(f, filepath.Join(to, filepath.Base(f))); err != nil {
			core.Log.Warnf("journaux du moteur : %v", err)
		}
	}
}
