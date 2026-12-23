// Package legacy importe, au premier démarrage d'une version 2.2 ou plus, les données que les
// versions 2.1 et antérieures rangeaient dans des fichiers à côté de l'exe, puis supprime ces fichiers :
//
//	config.ini                  onglet_dev → dev.enabled de settings.json ; [forcer] abandonné
//	downloads.json (+ .bak)     liste des téléchargements → data.db
//	logs\telechargements\       journal de chaque téléchargement → data.db
//	torrents\                   liste, .torrent, listes de trackers, pièces vérifiées → data.db ;
//	                            journaux du moteur → logs\
//
// config.ini est lu tout de suite au démarrage (dev.enabled sert dès ce lancement). Le reste
// est importé en arrière-plan une fois l'interface prête, entre deux notifications (main.go) :
// les modules démarrent avec ce qui est déjà en base et ajoutent ensuite ce qui a été importé
// (LoadImported). Un import interrompu reprend au démarrage suivant (rien n'est écrasé en base).
package legacy

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/downloader"
	"ngblays-downloader/internal/store"
	"ngblays-downloader/internal/torrent"
)

// ConfigINI lit onglet_dev dans l'ancien config.ini (found : le fichier existe) et renvoie les
// réglages de [forcer], qui ne sont plus appliqués. Le fichier n'est pas supprimé ici : voir
// RemoveConfigINI, une fois dev.enabled enregistré.
func ConfigINI(dir string) (devTab, found bool, forced []string) {
	f, err := os.Open(filepath.Join(dir, "config.ini"))
	if err != nil {
		return false, false, nil
	}
	defer f.Close()
	section := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\xef\xbb\xbf"))
		if line == "" || line[0] == ';' || line[0] == '#' {
			continue
		}
		if line[0] == '[' && line[len(line)-1] == ']' {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, val = strings.TrimSpace(key), strings.Trim(strings.TrimSpace(val), `"`)
		switch {
		case section == "interface" && strings.EqualFold(key, "onglet_dev"):
			devTab, _ = strconv.ParseBool(val)
		case section == "forcer":
			forced = append(forced, key+" = "+val)
		}
	}
	return devTab, true, forced
}

func RemoveConfigINI(dir string) error {
	err := os.Remove(filepath.Join(dir, "config.ini"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Sources : où trouver les anciennes données.
type Sources struct {
	Dir        string // dossier de l'exe
	StateFile  string // downloads.stateFile de l'ancien settings.json ; vide : <Dir>\downloads.json
	JournalDir string // journal.dir de l'ancien settings.json ; vide : <Dir>\logs\telechargements
}

func (s Sources) stateFile() string {
	if s.StateFile != "" {
		return s.StateFile
	}
	return filepath.Join(s.Dir, "downloads.json")
}

func (s Sources) journalDir() string {
	if s.JournalDir != "" {
		return s.JournalDir
	}
	return filepath.Join(s.Dir, "logs", "telechargements")
}

func (s Sources) torrentDir() string { return filepath.Join(s.Dir, "torrents") }

// LogsDir : dossier des journaux (journal technique, journal du moteur torrent).
func LogsDir(dir string) string { return filepath.Join(dir, "logs") }

// Pending : il reste des anciennes données à importer.
func Pending(s Sources) bool {
	return len(downloader.LegacyFiles(s.stateFile(), s.journalDir())) > 0 || torrent.HasLegacy(s.torrentDir())
}

// Result : ce qui a été ajouté en base.
type Result struct {
	Downloads int
	Torrents  int
}

// Run importe tout ce qui reste. Une partie qui échoue n'empêche pas l'autre ; ses fichiers restent
// en place (nouvel essai au démarrage suivant).
func Run(db *store.DB, s Sources) (Result, error) {
	var r Result
	var errs []error
	n, err := downloader.ImportLegacy(db, s.stateFile(), s.journalDir())
	r.Downloads = n
	if err != nil {
		errs = append(errs, err)
	}
	n, err = torrent.ImportLegacy(db, s.torrentDir(), LogsDir(s.Dir))
	r.Torrents = n
	if err != nil {
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		core.Log.Errorf("import des anciennes données : %v", err)
		return r, err
	}
	core.Log.Infof("import des anciennes données : %d téléchargement(s), %d torrent(s)", r.Downloads, r.Torrents)
	return r, nil
}

// RemoveOldCache supprime <exe>\cache\ (icônes des notifications des versions 2.1 et antérieures,
// désormais dans %TEMP%).
func RemoveOldCache(dir string) {
	cache := filepath.Join(dir, "cache")
	os.RemoveAll(filepath.Join(cache, "notifications"))
	os.Remove(cache) // seulement s'il est vide
}
