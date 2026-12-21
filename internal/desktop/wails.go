package desktop

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"unsafe"
)

// wailsWebView renvoie ce que Wails v2 ne publie pas : son WebView2 (*edge.Chromium) et la
// fonction qui exécute du code sur le thread de la fenêtre (Window.Invoke). Lus par réflexion
// dans le Frontend que Wails range dans le contexte (champs chromium et mainWindow, Wails
// v2.17). Si Wails change, l'erreur le dit et la page n'est simplement plus mise en pause ;
// avec `wails dev` aussi (le Frontend y est enveloppé).
func wailsWebView(ctx context.Context) (chromium any, invoke func(func()) bool, err error) {
	fe := ctx.Value("frontend") //nolint:staticcheck // clé choisie par Wails
	if fe == nil {
		return nil, nil, errors.New("pas de frontend Wails dans le contexte")
	}
	v := reflect.ValueOf(fe)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return nil, nil, fmt.Errorf("frontend Wails inattendu : %T", fe)
	}
	field := func(name string) (reflect.Value, error) {
		f := v.Elem().FieldByName(name)
		if !f.IsValid() {
			return reflect.Value{}, fmt.Errorf("%T : champ %s absent (version de Wails ?)", fe, name)
		}
		// champ non exporté : relu à la même adresse pour pouvoir s'en servir
		return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem(), nil
	}
	c, err := field("chromium")
	if err != nil {
		return nil, nil, err
	}
	w, err := field("mainWindow")
	if err != nil {
		return nil, nil, err
	}
	if c.Kind() != reflect.Pointer || w.Kind() != reflect.Pointer {
		return nil, nil, fmt.Errorf("%T : chromium ou mainWindow n'est plus un pointeur (version de Wails ?)", fe)
	}
	if c.IsNil() || w.IsNil() {
		return nil, nil, errors.New("WebView2 pas encore créé")
	}
	var inv func(func()) bool
	if m := w.MethodByName("Invoke"); m.IsValid() {
		inv, _ = m.Interface().(func(func()) bool)
	}
	if inv == nil {
		return nil, nil, fmt.Errorf("%s : pas de méthode Invoke(func()) bool", w.Type())
	}
	return c.Interface(), inv, nil
}
