// Package update cherche une nouvelle version de l'appli dans les releases GitHub du dépôt
// (API publique, sans compte) et télécharge ses fichiers en vérifiant leur empreinte SHA-256
// (SHA256SUMS.txt de la même release). L'installation est dans install.go, le suivi dans module.go.
package update

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// APIBase : adresse de l'API GitHub (remplacée dans les tests).
var APIBase = "https://api.github.com"

// Noms des fichiers d'une release (Makefile, cible dist ; .github/workflows/release.yml).
const (
	appID    = "ngblays-downloader"
	sumsName = "SHA256SUMS.txt"
	maxSize  = 200 << 20 // taille maximale d'un fichier téléchargé
)

// Asset : un fichier d'une release.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

// Release : la dernière version publiée.
type Release struct {
	Version  string // X.Y.Z.W, sans le « v » du tag
	URL      string // page de la release sur GitHub
	Setup    Asset  // ngblays-downloader-setup-<version>.exe ; Name vide s'il manque
	Portable Asset  // ngblays-downloader-portable-<version>.exe
	Sums     Asset  // SHA256SUMS.txt
}

// Parse lit une version X.Y.Z.W (le « v » d'un tag est accepté).
func Parse(v string) ([4]int, bool) {
	var out [4]int
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".")
	if len(parts) != 4 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 65535 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// Newer indique si la version latest est plus récente que current. Une version illisible
// n'est jamais plus récente.
func Newer(latest, current string) bool {
	l, ok1 := Parse(latest)
	c, ok2 := Parse(current)
	if !ok1 || !ok2 {
		return false
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

type apiRelease struct {
	TagName    string  `json:"tag_name"`
	HTMLURL    string  `json:"html_url"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []Asset `json:"assets"`
}

// Latest demande à GitHub la dernière release du dépôt repo (« propriétaire/dépôt »).
func Latest(client *http.Client, repo, userAgent string) (Release, error) {
	req, err := http.NewRequest("GET", APIBase+"/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", userAgent) // exigé par l'API GitHub
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("GitHub injoignable : %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return Release{}, errors.New("aucune version publiée")
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return Release{}, errors.New("GitHub refuse pour l'instant (trop de demandes) : réessaie plus tard")
	case resp.StatusCode != http.StatusOK:
		return Release{}, fmt.Errorf("réponse inattendue de GitHub : %s", resp.Status)
	}
	var r apiRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r); err != nil {
		return Release{}, fmt.Errorf("réponse de GitHub illisible : %w", err)
	}
	return fromAPI(r, repo)
}

func fromAPI(r apiRelease, repo string) (Release, error) {
	if r.Draft || r.Prerelease {
		return Release{}, errors.New("la dernière release n'est pas une version publiée")
	}
	v := strings.TrimPrefix(r.TagName, "v")
	if _, ok := Parse(v); !ok {
		return Release{}, fmt.Errorf("version inconnue dans le tag %q", r.TagName)
	}
	out := Release{Version: v, URL: r.HTMLURL}
	// Seule une adresse du dépôt est gardée : elle sera ouverte dans le navigateur.
	if !strings.HasPrefix(out.URL, "https://github.com/"+repo+"/releases/") {
		out.URL = "https://github.com/" + repo + "/releases/tag/" + r.TagName
	}
	for _, a := range r.Assets {
		if !strings.HasPrefix(a.URL, "https://") {
			continue
		}
		switch a.Name {
		case appID + "-setup-" + v + ".exe":
			out.Setup = a
		case appID + "-portable-" + v + ".exe":
			out.Portable = a
		case sumsName:
			out.Sums = a
		}
	}
	return out, nil
}

// ParseSums lit un fichier SHA256SUMS.txt (sortie de sha256sum) : empreinte par nom de fichier.
func ParseSums(data []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		sum, name, ok := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		if !ok || len(sum) != 64 {
			continue
		}
		name = strings.TrimPrefix(strings.TrimSpace(name), "*") // « *nom » : mode binaire
		if _, err := hex.DecodeString(sum); err == nil && name != "" {
			out[name] = strings.ToLower(sum)
		}
	}
	return out
}

// FileVersion : la version d'un fichier téléchargé (setup ou exe portable d'une release), d'après
// son nom. ok vaut false pour tout autre fichier.
func FileVersion(name string) (version string, ok bool) {
	for _, kind := range []string{"-setup-", "-portable-"} {
		prefix := appID + kind
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ".exe") {
			v := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".exe")
			if _, ok := Parse(v); ok {
				return v, true
			}
		}
	}
	return "", false
}

// Download télécharge asset dans le dossier dir et vérifie son empreinte, donnée par le
// fichier sums de la même release. Renvoie le chemin du fichier ; rien n'est gardé en cas d'erreur.
// Un fichier déjà téléchargé avec la bonne empreinte est gardé tel quel : seul sums est demandé.
func Download(client *http.Client, asset, sums Asset, dir, userAgent string) (string, error) {
	if asset.Name == "" || filepath.Base(asset.Name) != asset.Name {
		return "", errors.New("fichier absent de la release")
	}
	if sums.Name == "" {
		return "", errors.New("pas de " + sumsName + " dans la release : impossible de vérifier le fichier")
	}
	list, err := fetch(client, sums.URL, userAgent, 1<<20)
	if err != nil {
		return "", fmt.Errorf("%s : %w", sumsName, err)
	}
	want, ok := ParseSums(list)[asset.Name]
	if !ok {
		return "", fmt.Errorf("%s absent de %s", asset.Name, sumsName)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, asset.Name)
	if fileSum(path) == want {
		return path, nil
	}
	tmp := path + ".part"
	if err := fetchTo(client, asset.URL, userAgent, tmp, want); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("%s : %w", asset.Name, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, nil
}

func get(client *http.Client, url, userAgent string) (*http.Response, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("téléchargement refusé : %s", resp.Status)
	}
	return resp, nil
}

func fetch(client *http.Client, url, userAgent string, limit int64) ([]byte, error) {
	resp, err := get(client, url, userAgent)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// fileSum : empreinte SHA-256 du fichier path, vide s'il est illisible.
func fileSum(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// fetchTo écrit le fichier téléchargé dans path et vérifie son empreinte SHA-256.
func fetchTo(client *http.Client, url, userAgent, path, sum string) error {
	resp, err := get(client, url, userAgent)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxSize+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		return err
	case n > maxSize:
		return errors.New("fichier trop gros")
	case hex.EncodeToString(h.Sum(nil)) != sum:
		return errors.New("empreinte SHA-256 différente de celle de la release : fichier abîmé ou modifié")
	}
	return nil
}
