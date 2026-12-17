package shellicon

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Appels directs au shell Windows (sans CGO) :
//   - icône d'un type : SHGetFileInfoW (index dans la liste d'images système, d'après l'extension
//     seule) puis SHGetImageList(SHIL_EXTRALARGE) → IImageList::GetIcon, en 48 px ;
//   - icône propre ou miniature d'un fichier : IShellItemImageFactory::GetImage, comme l'Explorateur.
//
// Les objets COM du shell exigent un thread initialisé en « apartment » : un seul thread dédié,
// verrouillé, de priorité inférieure à la normale, traite les demandes une par une.

var (
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pSHGetFileInfoW              = shell32.NewProc("SHGetFileInfoW")
	pSHGetImageList              = shell32.NewProc("SHGetImageList")
	pSHCreateItemFromParsingName = shell32.NewProc("SHCreateItemFromParsingName")
	pGetIconInfo                 = user32.NewProc("GetIconInfo")
	pDestroyIcon                 = user32.NewProc("DestroyIcon")
	pGetDC                       = user32.NewProc("GetDC")
	pReleaseDC                   = user32.NewProc("ReleaseDC")
	pGetObjectW                  = gdi32.NewProc("GetObjectW")
	pGetDIBits                   = gdi32.NewProc("GetDIBits")
	pDeleteObject                = gdi32.NewProc("DeleteObject")
	pSetThreadPriority           = kernel32.NewProc("SetThreadPriority")

	iidImageList             = windows.GUID{Data1: 0x46EB5926, Data2: 0x582E, Data3: 0x4017, Data4: [8]byte{0x9F, 0xDF, 0xE8, 0x99, 0x8D, 0xAA, 0x09, 0x50}}
	iidShellItemImageFactory = windows.GUID{Data1: 0xbcc18b79, Data2: 0xba16, Data3: 0x442f, Data4: [8]byte{0x80, 0xc4, 0x8a, 0x59, 0xc3, 0x0c, 0x46, 0x3b}}
)

const (
	shgfiIcon              = 0x100
	shgfiSysIconIndex      = 0x4000
	shgfiUseFileAttributes = 0x10
	fileAttributeNormal    = 0x80
	shilExtraLarge         = 2 // 48 px
	ildTransparent         = 1

	siigbfIconOnly      = 0x4
	siigbfThumbnailOnly = 0x8

	threadPriorityBelowNormal = -1
)

type shfileinfo struct {
	hIcon         uintptr
	iIcon         int32
	dwAttributes  uint32
	szDisplayName [260]uint16
	szTypeName    [80]uint16
}

type iconinfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

type bitmap struct {
	bmType       int32
	bmWidth      int32
	bmHeight     int32
	bmWidthBytes int32
	bmPlanes     uint16
	bmBitsPixel  uint16
	bmBits       uintptr
}

type bitmapInfo struct {
	size          uint32
	width, height int32
	planes, bits  uint16
	compression   uint32
	sizeImage     uint32
	xppm, yppm    int32
	clrUsed       uint32
	clrImportant  uint32
	colors        [4]uint32 // table de couleurs (inutilisée en 32 bits), par sécurité
}

// Objet COM : le premier mot est la table des méthodes. IUnknown : 0 QueryInterface, 1 AddRef, 2 Release.
type comObj struct{ vtbl *[16]uintptr }

func (o *comObj) call(i int, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.vtbl[i], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return r
}
func (o *comObj) release() { o.call(2) }

func failed(hr uintptr) bool { return int32(hr) < 0 }

type job struct {
	fn    func() (image.Image, error)
	reply chan result
}
type result struct {
	img image.Image
	err error
}

type winShell struct {
	jobs chan job
	once sync.Once
	done chan struct{}
}

// New démarre le thread du shell.
func New() Shell {
	s := &winShell{jobs: make(chan job, 64), done: make(chan struct{})}
	go s.run()
	return s
}

func (s *winShell) run() {
	runtime.LockOSThread() // COM : tout sur le même thread
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil {
		defer windows.CoUninitialize()
	}
	prio := int32(threadPriorityBelowNormal)
	pSetThreadPriority.Call(uintptr(windows.CurrentThread()), uintptr(prio))
	for {
		select {
		case <-s.done:
			return
		case j := <-s.jobs:
			img, err := j.fn()
			j.reply <- result{img, err}
		}
	}
}

func (s *winShell) Close() { s.once.Do(func() { close(s.done) }) }

func (s *winShell) do(fn func() (image.Image, error)) (image.Image, error) {
	j := job{fn: fn, reply: make(chan result, 1)}
	select {
	case s.jobs <- j:
	case <-s.done:
		return nil, errors.New("arrêté")
	case <-time.After(timeout):
		return nil, errors.New("file des icônes pleine")
	}
	select {
	case r := <-j.reply:
		return r.img, r.err
	case <-time.After(timeout):
		return nil, errors.New("délai dépassé")
	}
}

func (s *winShell) Ext(ext string) (image.Image, error) {
	return s.do(func() (image.Image, error) { return extIcon(ext) })
}

func (s *winShell) File(path string, size int, thumb bool) (image.Image, error) {
	return s.do(func() (image.Image, error) { return fileImage(path, size, thumb) })
}

// ---------- icône d'un type ----------

func extIcon(ext string) (image.Image, error) {
	name, err := windows.UTF16PtrFromString("x" + ext) // le fichier n'a pas besoin d'exister
	if err != nil {
		return nil, err
	}
	var sfi shfileinfo
	if r, _, _ := pSHGetFileInfoW.Call(uintptr(unsafe.Pointer(name)), fileAttributeNormal, uintptr(unsafe.Pointer(&sfi)),
		unsafe.Sizeof(sfi), shgfiSysIconIndex|shgfiUseFileAttributes); r != 0 {
		var il *comObj
		if hr, _, _ := pSHGetImageList.Call(shilExtraLarge, uintptr(unsafe.Pointer(&iidImageList)), uintptr(unsafe.Pointer(&il))); !failed(hr) && il != nil {
			defer il.release()
			var hi uintptr
			if hr := il.call(10, uintptr(sfi.iIcon), ildTransparent, uintptr(unsafe.Pointer(&hi))); !failed(hr) && hi != 0 { // IImageList::GetIcon
				defer pDestroyIcon.Call(hi)
				return iconImage(hi)
			}
		}
	}
	// repli : icône 32 px
	sfi = shfileinfo{}
	if r, _, _ := pSHGetFileInfoW.Call(uintptr(unsafe.Pointer(name)), fileAttributeNormal, uintptr(unsafe.Pointer(&sfi)),
		unsafe.Sizeof(sfi), shgfiIcon|shgfiUseFileAttributes); r == 0 || sfi.hIcon == 0 {
		return nil, fmt.Errorf("pas d'icône pour %s", ext)
	}
	defer pDestroyIcon.Call(sfi.hIcon)
	return iconImage(sfi.hIcon)
}

// ---------- icône propre ou miniature d'un fichier ----------

func fileImage(path string, size int, thumb bool) (image.Image, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var f *comObj
	if hr, _, _ := pSHCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&iidShellItemImageFactory)),
		uintptr(unsafe.Pointer(&f))); failed(hr) || f == nil {
		return nil, fmt.Errorf("SHCreateItemFromParsingName : 0x%08x", uint32(hr))
	}
	defer f.release()
	flags := uintptr(siigbfIconOnly)
	if thumb {
		flags = siigbfThumbnailOnly // échoue si le type n'a pas de miniature : c'est voulu
	}
	sz := uintptr(uint32(size)) | uintptr(uint32(size))<<32 // SIZE passé par valeur (8 octets) en x64
	var hbm uintptr
	if hr := f.call(3, sz, flags, uintptr(unsafe.Pointer(&hbm))); failed(hr) || hbm == 0 { // IShellItemImageFactory::GetImage
		return nil, fmt.Errorf("GetImage : 0x%08x", uint32(hr))
	}
	defer pDeleteObject.Call(hbm)
	px, w, h, err := bits(hbm)
	if err != nil {
		return nil, err
	}
	return toRGBA(px, w, h, nil), nil
}

// ---------- conversions GDI ----------

func iconImage(hi uintptr) (image.Image, error) {
	var ii iconinfo
	if r, _, _ := pGetIconInfo.Call(hi, uintptr(unsafe.Pointer(&ii))); r == 0 {
		return nil, errors.New("GetIconInfo")
	}
	if ii.hbmMask != 0 {
		defer pDeleteObject.Call(ii.hbmMask)
	}
	if ii.hbmColor == 0 {
		return nil, errors.New("icône monochrome")
	}
	defer pDeleteObject.Call(ii.hbmColor)
	px, w, h, err := bits(ii.hbmColor)
	if err != nil {
		return nil, err
	}
	var mask []byte
	if ii.hbmMask != 0 {
		if m, mw, mh, err := bits(ii.hbmMask); err == nil && mw == w && mh == h {
			mask = m
		}
	}
	return toRGBA(px, w, h, mask), nil
}

// bits lit un bitmap GDI en BGRA 32 bits, de haut en bas.
func bits(hbm uintptr) ([]byte, int, int, error) {
	var bm bitmap
	if r, _, _ := pGetObjectW.Call(hbm, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r == 0 {
		return nil, 0, 0, errors.New("GetObject")
	}
	w, h := int(bm.bmWidth), int(bm.bmHeight)
	if h < 0 {
		h = -h
	}
	if w <= 0 || h <= 0 || w > 4096 || h > 4096 {
		return nil, 0, 0, fmt.Errorf("taille inattendue %d×%d", w, h)
	}
	bi := bitmapInfo{size: 40, width: int32(w), height: -int32(h), planes: 1, bits: 32}
	px := make([]byte, w*h*4)
	hdc, _, _ := pGetDC.Call(0)
	defer pReleaseDC.Call(0, hdc)
	if r, _, _ := pGetDIBits.Call(hdc, hbm, 0, uintptr(h), uintptr(unsafe.Pointer(&px[0])), uintptr(unsafe.Pointer(&bi)), 0); r == 0 {
		return nil, 0, 0, errors.New("GetDIBits")
	}
	return px, w, h, nil
}
