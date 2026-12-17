// Package shellicon obtient du shell Windows les icônes et miniatures de fichiers :
// icône d'un type (d'après l'extension, sans que le fichier existe), icône propre à un fichier,
// miniature du contenu. Hors Windows, New renvoie nil : rien n'est fourni.
package shellicon

import (
	"image"
	"time"
)

// timeout : attente maximale d'une demande (file pleine, ou shell lent sur un fichier).
const timeout = 8 * time.Second

// Shell traite les demandes sur un thread dédié (COM), une par une.
type Shell interface {
	Ext(ext string) (image.Image, error)                         // icône du type, 48 px
	File(path string, size int, thumb bool) (image.Image, error) // icône du fichier, ou miniature si thumb
	Close()
}

// toRGBA convertit des pixels BGRA (format Windows, ligne par ligne de haut en bas) en image Go.
// Windows rend selon les cas un alpha « droit » ou déjà prémultiplié, ou pas d'alpha du tout
// (vieilles icônes : la transparence est alors dans le masque, 1 = transparent).
func toRGBA(bgra []byte, w, h int, mask []byte) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	n := w * h
	hasAlpha, straight := false, false
	for i := 0; i < n; i++ {
		a := bgra[i*4+3]
		if a != 0 {
			hasAlpha = true
		}
		if bgra[i*4] > a || bgra[i*4+1] > a || bgra[i*4+2] > a {
			straight = true
		}
	}
	for i := 0; i < n; i++ {
		b, g, r, a := bgra[i*4], bgra[i*4+1], bgra[i*4+2], bgra[i*4+3]
		if !hasAlpha {
			a = 255
			if mask != nil && mask[i*4] != 0 {
				a = 0
			}
			straight = true
		}
		if straight { // image.RGBA attend un alpha prémultiplié
			r, g, b = mul(r, a), mul(g, a), mul(b, a)
		}
		o := img.Pix[i*4 : i*4+4 : i*4+4]
		o[0], o[1], o[2], o[3] = r, g, b, a
	}
	return img
}

func mul(c, a byte) byte { return byte((uint16(c)*uint16(a) + 127) / 255) }
