//go:build !windows

package shellicon

// New : pas de shell hors Windows (tests, make ui) ; l'interface garde ses icônes par catégorie.
func New() Shell { return nil }
