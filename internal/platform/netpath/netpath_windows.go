package netpath

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// IsNetwork : chemin UNC, ou lettre d'un lecteur réseau (Z: monté sur un partage).
func IsNetwork(path string) bool {
	if unc(path) {
		return true
	}
	vol := filepath.VolumeName(path)
	if len(vol) != 2 || vol[1] != ':' {
		return false
	}
	root, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return false
	}
	return windows.GetDriveType(root) == windows.DRIVE_REMOTE
}
