// Package keepawake dépose une « demande d'alimentation » Windows (PowerCreateRequest /
// PowerSetRequest), visible avec `powercfg /requests` : rien n'est modifié dans les options
// d'alimentation. Hors Windows, sans effet.
package keepawake

// Kind : ce que la demande empêche.
type Kind int
