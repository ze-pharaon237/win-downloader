//go:build !windows

package tray

// Hors Windows (vet, tests) : pas de zone de notification.

const Supported = false

type Tray struct{}

func New(string, Actions) *Tray { return &Tray{} }
func (*Tray) Start() error      { return nil }
func (*Tray) Show(bool)         {}
func (*Tray) SetTip(string)     {}
func (*Tray) SetTexts(Texts)    {}
func (*Tray) Close()            {}
