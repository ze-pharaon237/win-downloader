package torrent

// Persistance de la liste des torrents, à côté de l'exe (appli portable) :
//
//	torrents/torrents.json       la liste, dans l'ordre de la file
//	torrents/meta/<empreinte>.torrent   métadonnées, pour qu'un magnet repris ne les recherche pas
//
// Ce que le moteur sait des pièces vérifiées (pour ne pas tout relire au démarrage) est son affaire :
// une seule base pour tous les torrents, dans le même dossier (engine_anacrolix.go).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const stateVersion = 1

type stateFile struct {
	Version  int      `json:"version"`
	Torrents []record `json:"torrents"`
}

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

func (m *Module) statePath() string { return filepath.Join(m.stateDir, "torrents.json") }
func (m *Module) metaPath(id string) string {
	return filepath.Join(m.stateDir, "meta", id+".torrent")
}

func loadState(path string) ([]record, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f stateFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s illisible : %w", path, err)
	}
	return f.Torrents, nil
}

func writeFileAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func saveState(path string, recs []record) error {
	if recs == nil {
		recs = []record{}
	}
	b, _ := json.MarshalIndent(stateFile{Version: stateVersion, Torrents: recs}, "", "  ")
	return writeFileAtomic(path, b)
}
