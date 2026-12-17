package downloader

import (
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func fileName(resp *http.Response) string {
	if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
		return sanitize(params["filename"])
	}
	if u := resp.Request.URL; u != nil {
		if b, err := url.PathUnescape(path.Base(u.Path)); err == nil && b != "/" && b != "." {
			return sanitize(b)
		}
	}
	return "telechargement"
}

func sanitize(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.Trim(name, " .")
	if name == "" {
		return "telechargement"
	}
	return name
}

// uniquePath ajoute « (2) », « (3) »… si le fichier ou son .part existe déjà.
func uniquePath(dir, name string) string { return available(dir, name, true) }

// freeName : idem, sans regarder les .part (utilisé au moment de placer le fichier final).
func freeName(dir, name string) string { return available(dir, name, false) }

func available(dir, name string, withPart bool) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		n := name
		if i > 1 {
			n = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		p := filepath.Join(dir, n)
		_, e1 := os.Stat(p)
		free := os.IsNotExist(e1)
		if withPart {
			_, e2 := os.Stat(p + ".part")
			free = free && os.IsNotExist(e2)
		}
		if free {
			return p
		}
	}
}
