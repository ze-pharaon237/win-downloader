//go:build !windows

package webview

import "errors"

// Page : sans WebView2, rien à mettre en pause.
type Page struct{}

func New(any, func(func()) bool) (*Page, error) {
	return nil, errors.New("WebView2 : Windows seulement")
}

func (*Page) Hide()    {}
func (*Page) Show()    {}
func (*Page) Suspend() {}
