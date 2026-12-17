package keepawake

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Demande d'alimentation (PowerCreateRequest / PowerSetRequest) : contrairement à
// SetThreadExecutionState, elle n'est pas liée à un thread, ce qui convient aux goroutines.

var (
	kernel32          = windows.NewLazySystemDLL("kernel32.dll")
	procCreateRequest = kernel32.NewProc("PowerCreateRequest")
	procSetRequest    = kernel32.NewProc("PowerSetRequest")
	procClearRequest  = kernel32.NewProc("PowerClearRequest")
)

const (
	Display Kind = 0 // PowerRequestDisplayRequired : garder l'écran allumé
	System  Kind = 1 // PowerRequestSystemRequired : empêcher la mise en veille

	reasonVersion      = 0 // POWER_REQUEST_CONTEXT_VERSION
	reasonSimpleString = 1 // POWER_REQUEST_CONTEXT_SIMPLE_STRING
)

// reasonContext : REASON_CONTEXT, variante « chaîne simple » (l'union fait 3 mots machine).
type reasonContext struct {
	version uint32
	flags   uint32
	reason  *uint16
	_       [2]uintptr
}

// Request : une demande d'alimentation, créée au premier Set. La valeur zéro est prête à servir.
type Request struct{ h windows.Handle }

func (r *Request) open() error {
	if r.h != 0 {
		return nil
	}
	msg, _ := windows.UTF16PtrFromString("NgBlays - Downloader : téléchargement en cours")
	rc := reasonContext{version: reasonVersion, flags: reasonSimpleString, reason: msg}
	h, _, err := procCreateRequest.Call(uintptr(unsafe.Pointer(&rc)))
	if windows.Handle(h) == windows.InvalidHandle || h == 0 {
		return fmt.Errorf("PowerCreateRequest : %v", err)
	}
	r.h = windows.Handle(h)
	return nil
}

// Set pose (on) ou retire la demande du type donné.
func (r *Request) Set(kind Kind, on bool) error {
	if err := r.open(); err != nil {
		return err
	}
	p := procClearRequest
	if on {
		p = procSetRequest
	}
	if ok, _, err := p.Call(uintptr(r.h), uintptr(kind)); ok == 0 {
		return fmt.Errorf("%s : %v", p.Name, err)
	}
	return nil
}

// Close libère la demande (Windows la retire aussi si le processus s'arrête).
func (r *Request) Close() {
	if r.h != 0 {
		windows.CloseHandle(r.h)
		r.h = 0
	}
}
