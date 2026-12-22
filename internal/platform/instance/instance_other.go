//go:build !windows

package instance

import "time"

// Hors Windows : pas de verrou d'instance (Wails ne le crée que sous Windows).
func WaitGone(string, time.Duration) bool { return true }
