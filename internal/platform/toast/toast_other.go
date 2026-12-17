//go:build !windows

package toast

import "errors"

var errUnsupported = errors.New("notifications Windows indisponibles hors Windows")

func Push(title, body, icon, payload string) error { return errUnsupported }

// Hors Windows (tests, vet) : rien à nettoyer.
func RemoveRegistration(appDir string) (int, error) { return 0, nil }
