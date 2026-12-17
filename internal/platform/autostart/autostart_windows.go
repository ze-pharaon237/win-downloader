package autostart

// Lancement avec Windows (Réglages → Système) : une valeur dans
// HKCU\Software\Microsoft\Windows\CurrentVersion\Run, la méthode standard sans droits administrateur.
// C'est la seule chose que l'appli range hors de son dossier (avec l'enregistrement des
// notifications Windows) ; l'installateur la retire à la désinstallation.

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	runKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue = "ngblays-downloader"
)

// Set écrit ou retire la valeur. Pour la retirer, seulement si elle désigne CET exe :
// une autre copie de l'appli (portable, installée) garde son propre réglage.
func Set(on bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if on {
		return k.SetStringValue(runValue, `"`+exe+`" `+Flag)
	}
	cur, _, err := k.GetStringValue(runValue)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.Contains(strings.ToLower(cur), strings.ToLower(exe)) {
		return nil
	}
	return k.DeleteValue(runValue)
}
