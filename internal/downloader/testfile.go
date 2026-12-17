package downloader

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// testFile sert un fichier virtuel déterministe, lent et instable, pour tester le moteur
// et les visualiseurs sans dépendre d'internet :
//
//	GET /dev/testfile?size=2400MB&rate=15MB&fail=0.03
//
// size : taille totale ; rate : débit moyen par connexion (par seconde) ;
// fail : probabilité de coupure par seconde et par connexion.
// Les trois paramètres sont obligatoires. Publié seulement si Réglages → API → « Fichier de test » est activé.
func testFile(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	size, e1 := parseBytes(q.Get("size"))
	rate, e2 := parseBytes(q.Get("rate"))
	fail, e3 := strconv.ParseFloat(q.Get("fail"), 64)
	if err := errors.Join(e1, e2, e3); err != nil || size <= 0 || rate <= 0 || fail < 0 {
		http.Error(w, "usage : /dev/testfile?size=2400MB&rate=15MB&fail=0.03 (trois paramètres obligatoires)", http.StatusBadRequest)
		return
	}
	name := fmt.Sprintf("testfile-%s.bin", q.Get("size"))
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	vf := &virtualFile{size: size, rate: float64(rate), fail: fail, rnd: rand.New(rand.NewPCG(rand.Uint64(), 1))}
	vf.drift = 0.6 + 0.8*vf.rnd.Float64()
	http.ServeContent(w, r, name, time.Time{}, vf)
}

var pattern = func() []byte {
	b := make([]byte, 1<<20)
	r := rand.New(rand.NewPCG(42, 42))
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}()

// contentAt renvoie l'octet à la position off du fichier virtuel (contenu reproductible).
func contentAt(off int64) byte { return pattern[off%int64(len(pattern))] ^ byte(off>>20) }

type virtualFile struct {
	size, off  int64
	rate, fail float64
	drift      float64
	rnd        *rand.Rand
}

func (v *virtualFile) Read(p []byte) (int, error) {
	if v.off >= v.size {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), 64<<10, v.size-v.off))
	for i := 0; i < n; i++ {
		p[i] = contentAt(v.off + int64(i))
	}
	// débit qui dérive lentement autour de rate
	v.drift = min(1.5, max(0.4, v.drift+(v.rnd.Float64()-0.5)*0.08))
	secs := float64(n) / (v.rate * v.drift)
	time.Sleep(time.Duration(secs * float64(time.Second)))
	if v.rnd.Float64() < v.fail*secs {
		return 0, errors.New("coupure simulée")
	}
	v.off += int64(n)
	return n, nil
}

func (v *virtualFile) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		offset += v.off
	case io.SeekEnd:
		offset += v.size
	}
	if offset < 0 {
		return 0, errors.New("position négative")
	}
	v.off = offset
	return offset, nil
}

// parseBytes accepte « 2400MB », « 1.5GB », « 64KB » ou un nombre d'octets (unités décimales).
func parseBytes(s string) (int64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	mul := 1.0
	for _, u := range []struct {
		suf string
		m   float64
	}{{"GB", 1e9}, {"MB", 1e6}, {"KB", 1e3}, {"B", 1}} {
		if strings.HasSuffix(s, u.suf) {
			s, mul = strings.TrimSuffix(s, u.suf), u.m
			break
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("taille invalide %q", s)
	}
	return int64(f * mul), nil
}
