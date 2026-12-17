package core

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// AppConfig est la configuration de déploiement, lue dans config.ini à côté de l'exe au démarrage.
// Elle n'est jamais modifiée par l'interface. Tout le reste est dans settings.json (écran Réglages).
type AppConfig struct {
	Path   string
	DevTab bool              // [interface] onglet_dev : onglet Dev des Réglages, et application de ses réglages
	Force  map[string]string // [forcer] chemin.json = valeur : imposé au démarrage, sans modifier settings.json
}

const appConfigTemplate = `; NgBlays - Downloader : configuration de déploiement, lue au démarrage seulement.
; Les préférences d'utilisation se règlent dans l'appli (écran Réglages, fichier settings.json).

[interface]
; true : affiche l'onglet « Dev » des Réglages et applique ses réglages
; (fichier de test, journal technique détaillé). false : ses réglages sont conservés
; dans settings.json mais ne sont plus appliqués ; le journal technique ne garde que
; les avertissements et les erreurs.
onglet_dev = false

[forcer]
; Valeurs imposées au démarrage, prioritaires sur settings.json (qui n'est pas modifié).
; Utile quand l'appli ne démarre plus correctement, par exemple si le port de l'API est pris.
; Changer ensuite ce réglage dans l'appli reprend la main jusqu'au prochain démarrage.
; Clé = chemin du réglage dans settings.json. Exemples :
; api.addr = 127.0.0.1:8788
; api.enabled = false
; downloads.maxActive = 1
`

// LoadAppConfig lit config.ini, ou le crée (commenté) s'il n'existe pas.
func LoadAppConfig(path string) (AppConfig, error) {
	c := AppConfig{Path: path, Force: map[string]string{}}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, os.WriteFile(path, []byte(strings.ReplaceAll(appConfigTemplate, "\n", "\r\n")), 0o644)
	}
	if err != nil {
		return c, err
	}
	defer f.Close()

	var errs []error
	section := ""
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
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
			errs = append(errs, fmt.Errorf("ligne %d : « clé = valeur » attendu", n))
			continue
		}
		key, val = strings.TrimSpace(key), strings.Trim(strings.TrimSpace(val), `"`)
		switch section {
		case "interface":
			switch strings.ToLower(key) {
			case "onglet_dev":
				b, err := strconv.ParseBool(val)
				if err != nil {
					errs = append(errs, fmt.Errorf("ligne %d : onglet_dev : true ou false (%q)", n, val))
				}
				c.DevTab = b
			default:
				errs = append(errs, fmt.Errorf("ligne %d : clé inconnue %q dans [interface]", n, key))
			}
		case "forcer":
			c.Force[key] = val
		default:
			errs = append(errs, fmt.Errorf("ligne %d : section inconnue [%s] (attendu : [interface], [forcer])", n, section))
		}
	}
	if err := sc.Err(); err != nil {
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		return c, fmt.Errorf("%s :\n%w", path, err)
	}
	return c, nil
}
