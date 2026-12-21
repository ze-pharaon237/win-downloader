package backdrop

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"

	"ngblays-downloader/internal/platform/mainwin"
)

// Matériau de fond de la fenêtre (Windows 11 22H2+, build 22621) : DwmSetWindowAttribute
// (DWMWA_SYSTEMBACKDROP_TYPE). La fenêtre est créée translucide une fois pour toutes (desktop) ;
// le matériau se change ensuite à chaud. Sans transparence : aucun matériau, et l'interface
// peint un fond opaque.
const dwmwaSystemBackdropType = 38

var backdrops = map[string]int32{"clear": 1, "mica": 2, "acrylic": 3, "tabbed": 4}

// Supported : Windows sait appliquer les matériaux (Windows 11 22H2 ou plus récent).
func Supported() bool { return windows.RtlGetVersion().BuildNumber >= 22621 }

// Set applique le matériau effect (clear, mica, acrylic, tabbed), ou aucun si enabled est faux.
func Set(enabled bool, effect string) error {
	if !Supported() {
		return nil // Windows 10 ou 11 ancien : seule la transparence nette (fond de l'interface) s'applique
	}
	h := mainwin.Handle()
	if h == 0 {
		return errors.New("fenêtre introuvable")
	}
	v := int32(1) // aucun matériau
	if enabled {
		if b, ok := backdrops[effect]; ok {
			v = b
		}
	}
	return windows.DwmSetWindowAttribute(h, dwmwaSystemBackdropType, unsafe.Pointer(&v), 4)
}
