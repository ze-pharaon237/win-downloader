package shellicon

import "testing"

func TestToRGBA(t *testing.T) {
	// alpha droit : un pixel rouge à moitié transparent → prémultiplié
	img := toRGBA([]byte{0, 0, 255, 128}, 1, 1, nil)
	if p := img.Pix; p[0] != 128 || p[3] != 128 {
		t.Fatalf("alpha droit : %v", p)
	}
	// déjà prémultiplié : inchangé
	img = toRGBA([]byte{0, 0, 100, 128}, 1, 1, nil)
	if p := img.Pix; p[0] != 100 || p[3] != 128 {
		t.Fatalf("prémultiplié : %v", p)
	}
	// sans alpha : opaque, sauf là où le masque dit transparent
	img = toRGBA([]byte{1, 2, 3, 0, 1, 2, 3, 0}, 2, 1, []byte{0, 0, 0, 0, 255, 255, 255, 0})
	if p := img.Pix; p[3] != 255 || p[7] != 0 || p[0] != 3 {
		t.Fatalf("masque : %v", p)
	}
}
