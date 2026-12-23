// Package netpath : un chemin est-il sur un partage réseau ? (base data.db ouverte sans verrou,
// icônes des notifications : voir store et toast).
package netpath

import "strings"

// unc : chemin réseau écrit en entier (\\serveur\partage\…, \\wsl.localhost\…).
func unc(path string) bool {
	return strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//")
}
