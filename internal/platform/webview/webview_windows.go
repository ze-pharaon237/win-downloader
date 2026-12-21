package webview

import (
	"errors"
	"fmt"
	"reflect"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"

	"ngblays-downloader/internal/core"
)

// Page : le WebView2 de la fenêtre et l'exécution sur le thread de celle-ci.
type Page struct {
	c      *edge.Chromium
	invoke func(func()) bool
}

// New : chromium est le *edge.Chromium de Wails ; invoke exécute une fonction sur le thread de
// la fenêtre (sans attendre).
func New(chromium any, invoke func(func()) bool) (*Page, error) {
	c, ok := chromium.(*edge.Chromium)
	if !ok || c == nil {
		return nil, fmt.Errorf("WebView2 inattendu : %T", chromium)
	}
	if invoke == nil {
		return nil, errors.New("pas d'accès au thread de la fenêtre")
	}
	if trySuspendOffset == 0 {
		return nil, errors.New("go-webview2 : TrySuspend introuvable dans ICoreWebView2_3")
	}
	return &Page{c: c, invoke: invoke}, nil
}

func (p *Page) run(what string, f func() error) {
	if p == nil {
		return
	}
	if !p.invoke(func() {
		if err := f(); err != nil {
			core.Log.Debugf("page %s : %v", what, err)
		}
	}) {
		core.Log.Debugf("page %s : thread de la fenêtre injoignable", what)
	}
}

// Hide : WebView2 cesse de dessiner.
func (p *Page) Hide() { p.run("cachée", func() error { return p.c.Hide() }) }

// Show : WebView2 redessine ; une page suspendue reprend.
func (p *Page) Show() { p.run("affichée", func() error { return p.c.Show() }) }

// Suspend gèle la page (TrySuspend). Sans effet si elle est visible : WebView2 refuse.
func (p *Page) Suspend() {
	p.run("suspendue", func() error {
		w3 := p.c.GetICoreWebView2_3()
		if w3 == nil {
			return errors.New("ICoreWebView2_3 indisponible (WebView2 trop ancien)")
		}
		defer w3.Release()
		vtbl := *(*unsafe.Pointer)(unsafe.Pointer(w3)) // un objet COM commence par sa table de fonctions
		proc := edge.ComProc(*(*uintptr)(unsafe.Add(vtbl, trySuspendOffset)))
		hr, _, _ := proc.Call(uintptr(unsafe.Pointer(w3)), uintptr(unsafe.Pointer(&suspendDone)))
		if int32(hr) < 0 {
			return windows.Errno(hr)
		}
		return nil
	})
}

// Position de TrySuspend dans la table de fonctions d'ICoreWebView2_3, lue dans la description
// qu'en donne go-webview2 (champ non exporté) : pas de décompte à la main des méthodes héritées.
var trySuspendOffset = func() uintptr {
	vt, ok := reflect.TypeOf(edge.ICoreWebView2_3{}).FieldByName("vtbl")
	if !ok || vt.Type.Kind() != reflect.Pointer {
		return 0
	}
	f, ok := vt.Type.Elem().FieldByName("TrySuspend")
	if !ok {
		return 0
	}
	return f.Offset
}()

// suspendDone : ICoreWebView2TrySuspendCompletedHandler, réduit au minimum (résultat journalisé).
// Variable globale : WebView2 la garde jusqu'à l'appel de Invoke.
type suspendHandler struct{ vtbl *suspendHandlerVtbl }

type suspendHandlerVtbl struct{ queryInterface, addRef, release, invoke uintptr }

const eNoInterface = 0x80004002 // E_NOINTERFACE

var suspendDone = suspendHandler{vtbl: &suspendHandlerVtbl{
	queryInterface: windows.NewCallback(func(_, _ uintptr, ppv *uintptr) uintptr {
		*ppv = 0
		return eNoInterface
	}),
	addRef:  windows.NewCallback(func(uintptr) uintptr { return 1 }),
	release: windows.NewCallback(func(uintptr) uintptr { return 1 }),
	invoke: windows.NewCallback(func(_ uintptr, hr uintptr, ok int32) uintptr {
		switch {
		case int32(hr) < 0:
			core.Log.Debugf("page suspendue : %v", windows.Errno(hr))
		case ok == 0:
			core.Log.Debugf("page suspendue : refusé par WebView2 (page visible, son en cours…)")
		default:
			core.Log.Debugf("page suspendue")
		}
		return 0
	}),
}}
