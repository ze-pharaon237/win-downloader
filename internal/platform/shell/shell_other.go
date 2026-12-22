//go:build !windows

package shell

import (
	"os/exec"
	"path/filepath"
	"strings"
)

// Hors Windows (mode développement) : le gestionnaire de fichiers du bureau, sans sélection.
func Reveal(path string) error { return OpenDir(filepath.Dir(path)) }
func Open(path string) error   { return exec.Command("xdg-open", path).Start() }
func OpenDir(dir string) error { return exec.Command("xdg-open", dir).Start() }

// Run : arguments séparés aux espaces (hors Windows, seulement pour le développement).
func Run(exe, args, dir string) error {
	cmd := exec.Command(exe, strings.Fields(args)...)
	cmd.Dir = dir
	return cmd.Start()
}
