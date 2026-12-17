// appicon dessine l'icône de l'appli à partir du logo de la barre de titre (frontend/index.html) :
// cinq blocs et une flèche, dégradé ambre → rouge du thème Braise, sur une tuile sombre arrondie.
//
//	go run ./tools/appicon   (make icons)
//
// Écrit build/appicon.png (1024 px) et build/windows/icon.ico (16 à 256 px), que Wails embarque
// dans l'exe : barre des tâches, Alt+Tab, zone de notification, notifications Windows, installateur.
// Aucune dépendance : formes rendues par suréchantillonnage, ICO aux images PNG (Windows Vista+).
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

// Couleurs du logo (thème Braise) et de la tuile.
var (
	accent = [3]float64{0xff, 0xb3, 0x47}
	red    = [3]float64{0xff, 0x5a, 0x4e}
	tileHi = [3]float64{0x24, 0x1c, 0x17}
	tileLo = [3]float64{0x0d, 0x0a, 0x09}
)

// Formes du logo dans son repère d'origine (viewBox 0 0 16 16).
type rect struct{ x, y, w, h, r, op float64 }
type seg struct{ x0, y0, x1, y1 float64 }

var blocks = []rect{
	{1, 1, 4, 4, 1, 1}, {6, 1, 4, 4, 1, .7}, {11, 1, 4, 4, 1, .35},
	{1, 6, 4, 4, 1, .85}, {6, 6, 4, 4, 1, 1},
}
var arrow = []seg{{8, 11.5, 8, 15}, {8, 15, 6, 13}, {8, 15, 10, 13}}

const arrowW = 1.6

func main() {
	root := flag.String("root", ".", "racine du projet")
	flag.Parse()
	png1024 := render(1024)
	if err := writePNG(filepath.Join(*root, "build", "appicon.png"), png1024); err != nil {
		fail(err)
	}
	var imgs []*image.RGBA
	for _, s := range []int{16, 20, 24, 32, 40, 48, 64, 128, 256} {
		imgs = append(imgs, render(s))
	}
	if err := writeICO(filepath.Join(*root, "build", "windows", "icon.ico"), imgs); err != nil {
		fail(err)
	}
	fmt.Println("→ build/appicon.png, build/windows/icon.ico")
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// render dessine l'icône en size×size.
func render(size int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	// Petites tailles : tuile pleine et logo plus grand, pour rester lisible à 16 px.
	margin, radius, scale := .04, .22, .64
	if size <= 32 {
		margin, radius, scale = 0, .2, .78
	}
	ss := 4
	if size <= 64 {
		ss = 8
	}
	// repère du logo : contenu de x 1→15, y 1→15.8 (flèche comprise), centré dans la tuile
	const cx, cy, span = 8.0, 8.4, 14.8
	k := scale / span // unités du logo → fraction de l'icône
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var acc [4]float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					u := (float64(px) + (float64(sx)+.5)/float64(ss)) / float64(size)
					v := (float64(py) + (float64(sy)+.5)/float64(ss)) / float64(size)
					c := sample(u, v, margin, radius, cx, cy, k)
					for i := range 4 {
						acc[i] += c[i]
					}
				}
			}
			n := float64(ss * ss)
			a := acc[3] / n
			if a <= 0 {
				continue
			}
			// acc contient des couleurs prémultipliées
			img.SetRGBA(px, py, color.RGBA{clamp(acc[0] / n / a), clamp(acc[1] / n / a), clamp(acc[2] / n / a), clamp(a * 255)})
		}
	}
	return img
}

// sample renvoie la couleur prémultipliée (r, g, b en 0..255, a en 0..1) au point (u, v) de l'icône.
func sample(u, v, margin, radius, cx, cy, k float64) [4]float64 {
	// tuile
	in := 1 - 2*margin
	if sdRoundRect(u-.5, v-.5, in/2, in/2, radius*in) > 0 {
		return [4]float64{}
	}
	t := (v - margin) / in
	col := mix(tileHi, tileLo, t)
	// liseré clair très léger sur le haut de la tuile
	if d := sdRoundRect(u-.5, v-.5, in/2, in/2, radius*in); d > -.012 && v < .5 {
		col = mix(col, [3]float64{0x5a, 0x45, 0x36}, .55*(1-v*2))
	}
	// point dans le repère du logo
	x := cx + (u-.5)/k
	y := cy + (v-.5)/k
	px := 1 / k / 1024 // ~ un pixel de 1024 dans le repère du logo : bords nets
	for _, b := range blocks {
		d := sdRoundRect(x-(b.x+b.w/2), y-(b.y+b.h/2), b.w/2, b.h/2, b.r)
		if a := cover(d, px) * b.op; a > 0 {
			g := ((x-b.x)/b.w + (y-b.y)/b.h) / 2 // dégradé propre à chaque bloc, comme le SVG
			col = mix(col, mix(accent, red, g), a)
		}
	}
	var dmin = math.Inf(1)
	for _, s := range arrow {
		dmin = math.Min(dmin, sdSeg(x, y, s)-arrowW/2)
	}
	if a := cover(dmin, px); a > 0 {
		g := ((x-6)/4 + (y-11.5)/3.5) / 2
		col = mix(col, mix(accent, red, g), a)
	}
	return [4]float64{col[0], col[1], col[2], 1}
}

func cover(d, w float64) float64 { return math.Max(0, math.Min(1, .5-d/w)) }

func sdRoundRect(x, y, hw, hh, r float64) float64 {
	qx, qy := math.Abs(x)-hw+r, math.Abs(y)-hh+r
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func sdSeg(x, y float64, s seg) float64 {
	dx, dy := s.x1-s.x0, s.y1-s.y0
	t := math.Max(0, math.Min(1, ((x-s.x0)*dx+(y-s.y0)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(x-s.x0-t*dx, y-s.y0-t*dy)
}

func mix(a, b [3]float64, t float64) [3]float64 {
	t = math.Max(0, math.Min(1, t))
	return [3]float64{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

func clamp(v float64) uint8 { return uint8(math.Max(0, math.Min(255, math.Round(v)))) }

func writePNG(path string, img image.Image) error {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

// writeICO : en-tête ICONDIR, une entrée par taille, puis les images au format PNG.
func writeICO(path string, imgs []*image.RGBA) error {
	var data [][]byte
	for _, img := range imgs {
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			return err
		}
		data = append(data, b.Bytes())
	}
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, [3]uint16{0, 1, uint16(len(imgs))})
	off := 6 + 16*len(imgs)
	for i, img := range imgs {
		w := img.Bounds().Dx()
		dim := byte(w)
		if w >= 256 {
			dim = 0
		}
		out.Write([]byte{dim, dim, 0, 0})
		binary.Write(&out, binary.LittleEndian, [2]uint16{1, 32})
		binary.Write(&out, binary.LittleEndian, [2]uint32{uint32(len(data[i])), uint32(off)})
		off += len(data[i])
	}
	for _, d := range data {
		out.Write(d)
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}
