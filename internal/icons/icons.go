// Package icons fournit à l'interface les icônes Windows des fichiers : icône du type (d'après
// l'extension, sans que le fichier existe), icône propre au fichier (programmes, raccourcis…) et
// miniature du contenu (images, vidéos, PDF… quand Windows sait la produire).
//
// Tout passe par le shell Windows (internal/platform/shellicon), sur un thread dédié de basse priorité :
// le téléchargement n'attend jamais une icône. Hors Windows (tests, make ui), rien n'est fourni
// et l'interface affiche ses propres icônes par catégorie.
package icons

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/platform/shellicon"
)

const (
	IconSize  = 48  // icône du type ou du fichier (affichée en 20 px dans la liste, 48 px dans les détails)
	ThumbSize = 256 // miniature, dans un carré de 256 px (proportions gardées)
	maxCache  = 800
)

type Module struct {
	sh    shellicon.Shell
	mu    sync.Mutex
	cache map[string]string
}

func New() *Module { return &Module{cache: map[string]string{}} }

func (m *Module) Name() string { return "icons" }

func (m *Module) Start(context.Context, core.Emitter) error {
	m.sh = shellicon.New() // nil hors Windows
	return nil
}

func (m *Module) Stop(context.Context) error {
	if m.sh != nil {
		m.sh.Close()
	}
	return nil
}

func (m *Module) Bindings() []any        { return []any{&Service{m: m}} }
func (m *Module) Routes(core.HTTP)       {}
func (m *Module) Events() map[string]any { return nil }

// cached renvoie l'image en data URL (PNG), calculée une seule fois par clé. "" : pas d'image.
func (m *Module) cached(key string, get func() (image.Image, error)) string {
	m.mu.Lock()
	v, ok := m.cache[key]
	m.mu.Unlock()
	if ok {
		return v
	}
	if m.sh == nil {
		return ""
	}
	img, err := get()
	if err != nil {
		core.Log.Debugf("icône %s : %v", key, err)
	} else {
		v = dataURL(img)
	}
	m.mu.Lock()
	if len(m.cache) >= maxCache {
		clear(m.cache)
	}
	m.cache[key] = v
	m.mu.Unlock()
	return v
}

func dataURL(img image.Image) string {
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if enc.Encode(&b, img) != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

// fileKey change quand le fichier change : une icône ou une miniature périmée n'est pas resservie.
func fileKey(prefix, path string) (string, bool) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return "", false
	}
	return prefix + strings.ToLower(path) + "|" + strconv.FormatInt(st.ModTime().UnixNano(), 36) + "|" + strconv.FormatInt(st.Size(), 36), true
}

// Service : méthodes appelées par l'interface (window.go.icons.Service). Chaque méthode renvoie
// une image en data URL, ou "" si Windows n'en fournit pas.
type Service struct{ m *Module }

// Ext : icône Windows du type de fichier, d'après le nom ou l'extension (« film.mkv », « .mkv »).
func (s *Service) Ext(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if ext == "" && strings.HasPrefix(name, ".") {
		ext = strings.ToLower(name)
	}
	if ext == "" || len(ext) > 16 || strings.ContainsAny(ext, `\/:*?"<>|`) {
		ext = ".bin" // pas d'extension : icône générique de fichier
	}
	return s.m.cached("e:"+ext, func() (image.Image, error) { return s.m.sh.Ext(ext) })
}

// File : icône propre au fichier (icône d'un programme, d'un raccourci…), s'il existe.
func (s *Service) File(path string) string {
	key, ok := fileKey("f:", path)
	if !ok {
		return ""
	}
	return s.m.cached(key, func() (image.Image, error) { return s.m.sh.File(path, IconSize, false) })
}

// Thumb : miniature du contenu (images, vidéos, PDF…), si Windows sait la produire pour ce type.
func (s *Service) Thumb(path string) string {
	key, ok := fileKey("t:", path)
	if !ok {
		return ""
	}
	return s.m.cached(key, func() (image.Image, error) { return s.m.sh.File(path, ThumbSize, true) })
}
