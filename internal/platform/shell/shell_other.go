//go:build !windows

package shell

import (
	"os/exec"
	"path/filepath"
)

// Hors Windows (mode développement) : le gestionnaire de fichiers du bureau, sans sélection.
func Reveal(path string) error { return OpenDir(filepath.Dir(path)) }
func Open(path string) error   { return exec.Command("xdg-open", path).Start() }
func OpenDir(dir string) error { return exec.Command("xdg-open", dir).Start() }
