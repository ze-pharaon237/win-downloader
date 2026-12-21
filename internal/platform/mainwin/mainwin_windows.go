package mainwin

// Surveillance par SetWinEventHook (hors contexte, limité à ce processus) sur un thread dédié qui
// fait tourner sa propre boucle de messages : la procédure de fenêtre de Wails n'est pas touchée.
// Événements suivis : début et fin de réduction, fenêtre cachée ou affichée.

import (
	"errors"
	"os"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")

	pSetWinEventHook   = user32.NewProc("SetWinEventHook")
	pUnhookWinEvent    = user32.NewProc("UnhookWinEvent")
	pGetMessage        = user32.NewProc("GetMessageW")
	pPeekMessage       = user32.NewProc("PeekMessageW")
	pDispatchMessage   = user32.NewProc("DispatchMessageW")
	pPostThreadMessage = user32.NewProc("PostThreadMessageW")
	pIsWindowVisible   = user32.NewProc("IsWindowVisible")
	pIsIconic          = user32.NewProc("IsIconic")
)

const (
	eventMinimizeStart = 0x0016 // EVENT_SYSTEM_MINIMIZESTART
	eventMinimizeEnd   = 0x0017 // EVENT_SYSTEM_MINIMIZEEND
	eventShow          = 0x8002 // EVENT_OBJECT_SHOW
	eventHide          = 0x8003 // EVENT_OBJECT_HIDE
	winEventOutOfCtx   = 0x0000 // WINEVENT_OUTOFCONTEXT
	wmQuit             = 0x0012
	pmNoRemove         = 0x0000
)

type msg struct {
	HWnd     windows.HWND
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       struct{ X, Y int32 }
	LPrivate uint32
}

var (
	hwndMu   sync.Mutex
	hwnd     windows.HWND
	enumProc = windows.NewCallback(enumWindow) // créé une fois : Windows limite le nombre de rappels Go
)

func enumWindow(h windows.HWND, _ uintptr) uintptr {
	var p uint32
	windows.GetWindowThreadProcessId(h, &p)
	if p != uint32(os.Getpid()) {
		return 1
	}
	buf := make([]uint16, 64)
	if n, _ := windows.GetClassName(h, &buf[0], int32(len(buf))); windows.UTF16ToString(buf[:n]) == "wailsWindow" {
		hwnd = h // hwndMu est tenu par Handle pendant l'énumération
		return 0 // trouvée : arrêter l'énumération
	}
	return 1
}

// Handle retrouve la fenêtre Wails de ce processus (classe « wailsWindow »), 0 si elle n'existe
// pas encore (on recherchera au prochain appel).
func Handle() windows.HWND {
	hwndMu.Lock()
	defer hwndMu.Unlock()
	if hwnd != 0 {
		return hwnd
	}
	windows.EnumWindows(enumProc, nil)
	return hwnd
}

func isVisible(h windows.HWND) bool { r, _, _ := pIsWindowVisible.Call(uintptr(h)); return r != 0 }
func isIconic(h windows.HWND) bool  { r, _, _ := pIsIconic.Call(uintptr(h)); return r != 0 }

// Visible : la fenêtre est affichée et pas réduite.
func Visible() bool {
	h := Handle()
	return h != 0 && isVisible(h) && !isIconic(h)
}

// La procédure du hook ne reçoit pas de contexte Go : un seul watcher à la fois.
var (
	watchMu  sync.Mutex
	watching bool
	target   windows.HWND
	last     bool
	notify   func(bool)
	hookProc = windows.NewCallback(winEventProc)
)

func winEventProc(_ uintptr, event uint32, h windows.HWND, idObject, idChild int32, _, _ uint32) uintptr {
	if h != target || idObject != 0 || idChild != 0 { // seulement la fenêtre elle-même (OBJID_WINDOW, CHILDID_SELF)
		return 0
	}
	v := last
	switch event {
	case eventMinimizeStart, eventHide:
		v = false
	case eventMinimizeEnd:
		v = isVisible(h)
	case eventShow:
		v = !isIconic(h)
	}
	if v != last {
		last = v
		notify(v)
	}
	return 0
}

// Watch appelle onChange(visible) à chaque fois que la fenêtre passe de « à l'écran » à « réduite
// ou cachée », et inversement. onChange est appelée sur le thread de surveillance : elle doit
// rendre la main vite. stop arrête la surveillance et attend la fin du thread.
func Watch(onChange func(visible bool)) (stop func(), err error) {
	h := Handle()
	if h == 0 {
		return nil, errors.New("fenêtre introuvable")
	}
	watchMu.Lock()
	defer watchMu.Unlock()
	if watching {
		return nil, errors.New("fenêtre déjà surveillée")
	}
	target, last, notify = h, Visible(), onChange

	type started struct {
		tid uint32
		err error
	}
	ready, done := make(chan started, 1), make(chan struct{})
	go func() {
		// Thread fixé et jamais relâché : il disparaît avec la goroutine.
		runtime.LockOSThread()
		defer close(done)
		var m msg
		pPeekMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, pmNoRemove) // crée la file de messages du thread
		pid := uintptr(os.Getpid())
		h1, _, e1 := pSetWinEventHook.Call(eventMinimizeStart, eventMinimizeEnd, 0, hookProc, pid, 0, winEventOutOfCtx)
		h2, _, e2 := pSetWinEventHook.Call(eventShow, eventHide, 0, hookProc, pid, 0, winEventOutOfCtx)
		if h1 == 0 || h2 == 0 {
			for _, hk := range []uintptr{h1, h2} {
				if hk != 0 {
					pUnhookWinEvent.Call(hk)
				}
			}
			ready <- started{err: errors.Join(errors.New("SetWinEventHook"), e1, e2)}
			return
		}
		ready <- started{tid: windows.GetCurrentThreadId()}
		for {
			r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 { // WM_QUIT ou erreur
				break
			}
			pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
		pUnhookWinEvent.Call(h1)
		pUnhookWinEvent.Call(h2)
	}()
	s := <-ready
	if s.err != nil {
		<-done
		return nil, s.err
	}
	watching = true
	var once sync.Once
	return func() {
		once.Do(func() {
			pPostThreadMessage.Call(uintptr(s.tid), wmQuit, 0, 0)
			<-done
			watchMu.Lock()
			watching = false
			watchMu.Unlock()
		})
	}, nil
}
