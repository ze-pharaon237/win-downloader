// Package toast : notifications Windows (WinRT, comme Wails) avec une icône par type d'événement,
// et nettoyage de leur enregistrement dans le registre. Hors Windows, Push renvoie une erreur.
package toast

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Icônes des notifications Windows : une pastille colorée et un pictogramme blanc par type
// d'événement, dessinées ici (pas de fichier à embarquer) et écrites une fois dans
// <dossier de l'exe>/cache/notifications/<type>.png, puisque Windows les lit sur le disque.

type glyph struct {
	col   color.RGBA
	lines [][4]float64 // segments dans un carré 0..1 (épaisseur commune)
	dots  [][2]float64 // points ronds
}

var (
	colOk   = color.RGBA{0x2f, 0xc4, 0x86, 255}
	colErr  = color.RGBA{0xe8, 0x4a, 0x3f, 255}
	colWarn = color.RGBA{0xf0, 0xa0, 0x32, 255}
)

// arc approche un arc de cercle par des segments (centre, rayon, angles en degrés).
func arc(cx, cy, r, a0, a1 float64) [][4]float64 {
	var out [][4]float64
	const n = 10
	for i := 0; i < n; i++ {
		t0 := (a0 + (a1-a0)*float64(i)/n) * math.Pi / 180
		t1 := (a0 + (a1-a0)*float64(i+1)/n) * math.Pi / 180
		out = append(out, [4]float64{cx + r*math.Cos(t0), cy + r*math.Sin(t0), cx + r*math.Cos(t1), cy + r*math.Sin(t1)})
	}
	return out
}

var glyphs = map[string]glyph{
	"done":      {col: colOk, lines: [][4]float64{{.30, .52, .44, .66}, {.44, .66, .71, .36}}},                                               // coche
	"queueDone": {col: colOk, lines: [][4]float64{{.22, .52, .34, .65}, {.34, .65, .56, .40}, {.42, .58, .49, .65}, {.49, .65, .76, .37}}},   // double coche
	"error":     {col: colErr, lines: [][4]float64{{.35, .35, .65, .65}, {.65, .35, .35, .65}}},                                              // croix
	"apiError":  {col: colErr, lines: [][4]float64{{.50, .28, .50, .56}}, dots: [][2]float64{{.50, .71}}},                                    // !
	"linkDead":  {col: colWarn, lines: append(arc(.38, .58, .11, 45, 315), arc(.62, .42, .11, -135, 135)...)},                                // maillon cassé
	"exists":    {col: colWarn, lines: [][4]float64{{.33, .42, .67, .42}, {.33, .58, .67, .58}}},                                             // =
	"missing":   {col: colWarn, lines: append(arc(.50, .39, .12, 180, 400), [4]float64{.55, .50, .50, .58}), dots: [][2]float64{{.50, .72}}}, // ?
	"doubtful":  {col: colWarn, lines: [][4]float64{{.50, .28, .50, .56}}, dots: [][2]float64{{.50, .71}}},                                   // !
}

func segDist(px, py float64, s [4]float64) float64 {
	dx, dy := s[2]-s[0], s[3]-s[1]
	t := 0.0
	if l := dx*dx + dy*dy; l > 0 {
		t = math.Max(0, math.Min(1, ((px-s[0])*dx+(py-s[1])*dy)/l))
	}
	return math.Hypot(px-s[0]-t*dx, py-s[1]-t*dy)
}

// drawGlyph dessine la pastille en size×size, lissée par suréchantillonnage 4×4.
func drawGlyph(g glyph, size int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	const ss, stroke = 4, .045
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, gg, b, a float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					px := (float64(x) + (float64(sx)+.5)/ss) / float64(size)
					py := (float64(y) + (float64(sy)+.5)/ss) / float64(size)
					d := math.Hypot(px-.5, py-.5)
					if d > .48 {
						continue
					}
					white := false
					for _, s := range g.lines {
						if segDist(px, py, s) < stroke {
							white = true
							break
						}
					}
					for _, p := range g.dots {
						if math.Hypot(px-p[0], py-p[1]) < stroke*1.25 {
							white = true
						}
					}
					if white {
						r, gg, b = r+255, gg+255, b+255
					} else { // léger dégradé vertical sur la pastille
						k := 1.08 - .16*py
						r += math.Min(255, float64(g.col.R)*k)
						gg += math.Min(255, float64(g.col.G)*k)
						b += math.Min(255, float64(g.col.B)*k)
					}
					a += 255
				}
			}
			n := float64(ss * ss)
			img.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(gg / n), uint8(b / n), uint8(a / n)})
		}
	}
	return img
}

// IconDir : dans le dossier de l'appli (appDir, celui de l'exe), sauf si l'exe est sur un partage réseau (\\serveur\…, \\wsl$\…) :
// Windows refuse alors de charger l'image et affiche « New notification » à la place du texte.
// Dans ce cas seulement, les icônes vont dans %TEMP%\ngblays-downloader-notifications.
func IconDir(dir string) string {
	if strings.HasPrefix(dir, `\\`) || strings.HasPrefix(dir, "//") {
		return filepath.Join(os.TempDir(), "ngblays-downloader-notifications")
	}
	return filepath.Join(dir, "cache", "notifications")
}

var iconMu sync.Mutex

// Icon renvoie le chemin de l'icône du type d'événement, créée au besoin dans IconDir(appDir)
// ("" si le type est inconnu).
func Icon(appDir, kind string) string {
	g, ok := glyphs[kind]
	if !ok {
		return ""
	}
	iconMu.Lock()
	defer iconMu.Unlock()
	p := filepath.Join(IconDir(appDir), kind+".png")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return ""
	}
	f, err := os.Create(p)
	if err != nil {
		return ""
	}
	err = png.Encode(f, drawGlyph(g, 96))
	if f.Close() != nil || err != nil {
		os.Remove(p)
		return ""
	}
	return p
}
