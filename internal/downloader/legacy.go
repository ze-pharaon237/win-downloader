package downloader

// Import des données des versions 2.1 et antérieures : downloads.json (et sa copie .bak) et les
// journaux <id>.jsonl. Appelé une fois, au premier démarrage d'une version qui utilise data.db
// (internal/legacy). Les fichiers sont supprimés après un import réussi ; une ligne déjà en base
// (même id) est gardée telle quelle, ce qui permet de relancer un import interrompu.

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ngblays-downloader/internal/store"
)

// legacyFile : format de downloads.json.
type legacyFile struct {
	Version   int      `json:"version"`
	Downloads []record `json:"downloads"`
}

// LegacyFiles : les anciens fichiers présents (vide : rien à importer).
func LegacyFiles(stateFile, journalDir string) []string {
	var out []string
	for _, p := range []string{stateFile, stateFile + ".bak"} {
		if fileExists(p) {
			out = append(out, p)
		}
	}
	if m, _ := filepath.Glob(stateFile + ".illisible-*"); len(m) > 0 {
		out = append(out, m...)
	}
	if journalDir != "" {
		m, _ := filepath.Glob(filepath.Join(journalDir, "*.jsonl"))
		out = append(out, m...)
	}
	return out
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// ImportLegacy écrit en base la liste et les journaux des anciens fichiers, puis les supprime.
// Renvoie le nombre de téléchargements ajoutés.
func ImportLegacy(db *store.DB, stateFile, journalDir string) (int, error) {
	recs, err := readLegacy(stateFile)
	if err != nil {
		return 0, err
	}
	added := 0
	err = db.Tx(func(tx *sql.Tx) error {
		var pos int
		if err := tx.QueryRow("SELECT coalesce(max(pos) + 1, 0) FROM downloads").Scan(&pos); err != nil {
			return err
		}
		for _, r := range recs {
			if r.ID == "" {
				continue
			}
			segs := r.Segments
			r.Segments = nil
			js, _ := json.Marshal(r)
			res, err := tx.Exec("INSERT OR IGNORE INTO downloads(id, pos, record) VALUES (?, ?, ?)", r.ID, pos, string(js))
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				continue // déjà en base (import précédent interrompu avant la suppression des fichiers)
			}
			pos++
			added++
			if err := writeSegments(tx, r.ID, segs); err != nil {
				return err
			}
			if journalDir != "" {
				if err := importJournal(tx, r.ID, filepath.Join(journalDir, r.ID+".jsonl")); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("import de %s : %w", stateFile, err)
	}
	for _, p := range LegacyFiles(stateFile, journalDir) {
		os.Remove(p)
	}
	if journalDir != "" {
		os.Remove(journalDir) // seulement s'il est vide
	}
	return added, nil
}

// readLegacy lit downloads.json, ou sa copie .bak si le fichier principal est illisible.
func readLegacy(path string) ([]record, error) {
	recs, err := readLegacyFile(path)
	if err == nil {
		return recs, nil
	}
	if bak, berr := readLegacyFile(path + ".bak"); berr == nil {
		return bak, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return nil, err
}

func readLegacyFile(path string) ([]record, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f legacyFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s illisible : %w", path, err)
	}
	return f.Downloads, nil
}

// importJournal reprend les journalKeep dernières lignes d'un journal <id>.jsonl.
func importJournal(tx *sql.Tx, id, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return nil // pas de journal pour ce téléchargement
	}
	defer f.Close()
	var es []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil && strings.TrimSpace(e.M) != "" {
			es = append(es, e)
		}
	}
	if len(es) > journalKeep {
		es = es[len(es)-journalKeep:]
	}
	for _, e := range es {
		if _, err := tx.Exec("INSERT INTO download_log(download_id, t, level, conn, msg) VALUES (?, ?, ?, ?, ?)",
			id, e.T.Format(time.RFC3339Nano), e.L, e.C, e.M); err != nil {
			return err
		}
	}
	return nil
}
