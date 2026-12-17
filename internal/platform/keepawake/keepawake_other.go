//go:build !windows

package keepawake

// Hors Windows (tests, interface simulée) : aucune demande d'alimentation.
const (
	Display Kind = 0
	System  Kind = 1
)

type Request struct{}

func (*Request) Set(Kind, bool) error { return nil }
func (*Request) Close()               {}
