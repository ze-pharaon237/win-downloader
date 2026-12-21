//go:build !windows

package mainwin

// Visible : sans fenêtre native à surveiller, l'interface est considérée comme visible.
func Visible() bool { return true }

// Watch : rien à surveiller hors Windows.
func Watch(func(visible bool)) (stop func(), err error) { return func() {}, nil }
