//go:build !windows

package netpath

// IsNetwork : chemin UNC seulement (les tests et make ui tournent sous Linux).
func IsNetwork(path string) bool { return unc(path) }
