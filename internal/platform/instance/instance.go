// Package instance : l'appli ne tourne qu'en un exemplaire (verrou de Wails, internal/desktop). Après
// une mise à jour, la nouvelle version est lancée pendant que l'ancienne se ferme : elle attend que
// le verrou soit libéré, sinon Wails lui ferait passer la main à l'ancienne, qui s'en va.
package instance

// MutexName : nom du verrou que Wails crée pour SingleInstanceLock.UniqueId (wails/v2,
// internal/frontend/desktop/windows/single_instance.go).
func MutexName(uniqueID string) string { return "wails-app-" + uniqueID + "sim" }
