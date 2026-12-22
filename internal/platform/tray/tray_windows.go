package tray

// Icône de la zone de notification (à côté de l'horloge), en Win32 direct : Wails v2 n'en propose pas.
//
// Une goroutine fixée à son propre thread porte une fenêtre invisible qui reçoit les clics sur
// l'icône (Shell_NotifyIconW, NOTIFYICON_VERSION_4) et fait tourner sa boucle de messages.
// Clic gauche : ouvrir la fenêtre. Clic droit : menu (ouvrir, nouvelle version s'il y en a une, tout
// mettre en pause, tout reprendre, quitter). L'icône est celle de l'exe (build/windows/icon.ico) ; elle revient toute seule si
// l'Explorateur redémarre (message « TaskbarCreated »).

import (
	"errors"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"ngblays-downloader/internal/core"
)

var (
	user32  = windows.NewLazySystemDLL("user32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	pRegisterClassEx       = user32.NewProc("RegisterClassExW")
	pCreateWindowEx        = user32.NewProc("CreateWindowExW")
	pDefWindowProc         = user32.NewProc("DefWindowProcW")
	pGetMessage            = user32.NewProc("GetMessageW")
	pTranslateMessage      = user32.NewProc("TranslateMessage")
	pDispatchMessage       = user32.NewProc("DispatchMessageW")
	pPostMessage           = user32.NewProc("PostMessageW")
	pDestroyWindow         = user32.NewProc("DestroyWindow")
	pPostQuitMessage       = user32.NewProc("PostQuitMessage")
	pRegisterWindowMessage = user32.NewProc("RegisterWindowMessageW")
	pCreatePopupMenu       = user32.NewProc("CreatePopupMenu")
	pAppendMenu            = user32.NewProc("AppendMenuW")
	pSetMenuDefaultItem    = user32.NewProc("SetMenuDefaultItem")
	pTrackPopupMenu        = user32.NewProc("TrackPopupMenu")
	pDestroyMenu           = user32.NewProc("DestroyMenu")
	pSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	pGetCursorPos          = user32.NewProc("GetCursorPos")
	pLoadImage             = user32.NewProc("LoadImageW")
	pGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
	pShellNotifyIcon       = shell32.NewProc("Shell_NotifyIconW")
)

const (
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmNull        = 0x0000
	wmContextMenu = 0x007B
	wmLButtonUp   = 0x0202
	wmApp         = 0x8000
	wmTray        = wmApp + 1 // clics sur l'icône
	wmTrayQuit    = wmApp + 2 // fermeture de la fenêtre invisible

	ninSelect    = 0x0400
	ninKeySelect = 0x0401

	nimAdd        = 0
	nimModify     = 1
	nimDelete     = 2
	nimSetVersion = 4
	nifMessage    = 0x01
	nifIcon       = 0x02
	nifTip        = 0x04
	nifShowTip    = 0x80
	iconVersion4  = 4

	mfString    = 0x0000
	mfSeparator = 0x0800
	tpmRetCmd   = 0x0100
	tpmRightBtn = 0x0002

	imageIcon     = 1
	smCxSmIcon    = 49
	smCySmIcon    = 50
	appIconResID  = 3 // identifiant de l'icône dans l'exe (Wails : winc.AppIconID)
	trayIconID    = 1
	cmdOpen       = 1
	cmdPauseAll   = 2
	cmdResumeAll  = 3
	cmdQuit       = 4
	cmdUpdate     = 5
	maxTipRunes   = 127
	trayClassName = "ngblays-downloader-tray"
)

type notifyIconData struct {
	CbSize           uint32
	HWnd             windows.HWND
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            windows.Handle
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     windows.Handle
}

type wndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     windows.Handle
	HIcon         windows.Handle
	HCursor       windows.Handle
	HbrBackground windows.Handle
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       windows.Handle
}

type msg struct {
	HWnd    windows.HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

type Tray struct {
	name string // nom de l'appli : info-bulle par défaut
	act  Actions

	mu      sync.Mutex
	hwnd    windows.HWND
	icon    windows.Handle
	shown   bool
	tip     string
	texts   Texts
	created uint32 // message « TaskbarCreated »
	ready   chan error
}

// global : la procédure de fenêtre Win32 ne reçoit pas de contexte Go
var theTray *Tray

// New prépare l'icône (name : nom de l'appli, info-bulle par défaut) ; Start l'affiche.
func New(name string, act Actions) *Tray {
	return &Tray{name: name, act: act, tip: name,
		texts: Texts{Open: "Ouvrir", PauseAll: "Tout mettre en pause", ResumeAll: "Tout reprendre", Quit: "Quitter",
			UpdateNew: "Nouvelle version {v}…", UpdateReady: "Installer la version {v}"}}
}

// Start crée la fenêtre invisible et sa boucle de messages, sur un thread dédié.
func (t *Tray) Start() error {
	if theTray != nil {
		return errors.New("icône de la zone de notification déjà créée")
	}
	theTray = t
	t.ready = make(chan error, 1)
	go t.loop()
	return <-t.ready
}

func (t *Tray) loop() {
	runtime.LockOSThread() // la fenêtre et sa boucle de messages restent sur ce thread
	darkMenus()
	inst := windows.Handle(0)
	windows.GetModuleHandleEx(0, nil, &inst)
	cls, _ := windows.UTF16PtrFromString(trayClassName)
	wc := wndClassEx{LpfnWndProc: windows.NewCallback(trayWndProc), HInstance: inst, LpszClassName: cls}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		t.ready <- err
		return
	}
	name, _ := windows.UTF16PtrFromString(t.name)
	h, _, err := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(name)), 0,
		0, 0, 0, 0, 0, 0, uintptr(inst), 0)
	if h == 0 {
		t.ready <- err
		return
	}
	tc, _ := windows.UTF16PtrFromString("TaskbarCreated")
	created, _, _ := pRegisterWindowMessage.Call(uintptr(unsafe.Pointer(tc)))
	cx, _, _ := pGetSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := pGetSystemMetrics.Call(smCySmIcon)
	icon, _, _ := pLoadImage.Call(uintptr(inst), appIconResID, imageIcon, cx, cy, 0)
	t.mu.Lock()
	t.hwnd, t.created, t.icon = windows.HWND(h), uint32(created), windows.Handle(icon)
	t.mu.Unlock()
	t.ready <- nil

	var m msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func trayWndProc(hwnd, umsg, wparam, lparam uintptr) uintptr {
	t := theTray
	switch {
	case umsg == wmTray:
		switch lparam & 0xffff { // NOTIFYICON_VERSION_4 : événement dans le mot bas de lParam
		case ninSelect, ninKeySelect, wmLButtonUp:
			go t.act.Open()
		case wmContextMenu:
			t.menu(int32(int16(wparam&0xffff)), int32(int16(wparam>>16&0xffff)))
		}
		return 0
	case t != nil && umsg == uintptr(t.created) && t.created != 0:
		t.mu.Lock()
		if t.shown { // l'Explorateur a redémarré : l'icône a disparu, on la remet
			t.shown = false
			t.showLocked(true)
		}
		t.mu.Unlock()
		return 0
	case umsg == wmClose && t != nil:
		// WM_CLOSE sur cette fenêtre invisible = quitter vraiment (l'installateur s'en sert pour
		// fermer l'appli avant une mise à jour, même quand × ne fait que cacher la fenêtre)
		go t.act.Quit()
		return 0
	case umsg == wmTrayQuit:
		pDestroyWindow.Call(hwnd)
		return 0
	case umsg == wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, umsg, wparam, lparam)
	return r
}

// menu affiche le menu contextuel à la position donnée (coordonnées écran) et exécute le choix.
func (t *Tray) menu(x, y int32) {
	t.mu.Lock()
	tx, hwnd := t.texts, t.hwnd
	t.mu.Unlock()
	hm, _, _ := pCreatePopupMenu.Call()
	if hm == 0 {
		return
	}
	defer pDestroyMenu.Call(hm)
	add := func(id uintptr, s string) {
		p, _ := windows.UTF16PtrFromString(s)
		pAppendMenu.Call(hm, mfString, id, uintptr(unsafe.Pointer(p)))
	}
	add(cmdOpen, tx.Open)
	upd, ready := "", false
	if t.act.Update != nil {
		upd, ready = t.act.Update()
	}
	if upd != "" {
		label := tx.UpdateNew
		if ready {
			label = tx.UpdateReady
		}
		add(cmdUpdate, strings.ReplaceAll(label, "{v}", upd))
	}
	pAppendMenu.Call(hm, mfSeparator, 0, 0)
	add(cmdPauseAll, tx.PauseAll)
	add(cmdResumeAll, tx.ResumeAll)
	pAppendMenu.Call(hm, mfSeparator, 0, 0)
	add(cmdQuit, tx.Quit)
	pSetMenuDefaultItem.Call(hm, cmdOpen, 0) // « Ouvrir » en gras, comme le clic gauche
	if x == 0 && y == 0 {
		var pt struct{ X, Y int32 }
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		x, y = pt.X, pt.Y
	}
	// sans cela, le menu ne se ferme pas quand on clique ailleurs
	pSetForegroundWindow.Call(uintptr(hwnd))
	cmd, _, _ := pTrackPopupMenu.Call(hm, tpmRetCmd|tpmRightBtn, uintptr(x), uintptr(y), 0, uintptr(hwnd), 0)
	pPostMessage.Call(uintptr(hwnd), wmNull, 0, 0)
	var f func()
	switch cmd {
	case cmdOpen:
		f = t.act.Open
	case cmdPauseAll:
		f = t.act.PauseAll
	case cmdResumeAll:
		f = t.act.ResumeAll
	case cmdQuit:
		f = t.act.Quit
	case cmdUpdate:
		f = t.act.ShowUpdate
		if ready {
			f = t.act.InstallUpdate
		}
	}
	if f != nil {
		go f()
	}
}

// Show affiche ou retire l'icône (Réglages → Système).
func (t *Tray) Show(on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.showLocked(on)
}

func (t *Tray) showLocked(on bool) {
	if t.hwnd == 0 || on == t.shown {
		return
	}
	nid := t.dataLocked()
	if !on {
		pShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		t.shown = false
		return
	}
	nid.UFlags = nifMessage | nifIcon | nifTip | nifShowTip
	if r, _, err := pShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid))); r == 0 {
		core.Log.Warnf("zone de notification : %v", err)
		return
	}
	nid.UVersion = iconVersion4
	pShellNotifyIcon.Call(nimSetVersion, uintptr(unsafe.Pointer(&nid)))
	t.shown = true
}

func (t *Tray) dataLocked() notifyIconData {
	nid := notifyIconData{HWnd: t.hwnd, UID: trayIconID, UCallbackMessage: wmTray, HIcon: t.icon}
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	tip := []rune(t.tip)
	if len(tip) > maxTipRunes {
		tip = append(tip[:maxTipRunes-1], '…')
	}
	u := windows.StringToUTF16(string(tip))
	copy(nid.SzTip[:len(nid.SzTip)-1], u)
	return nid
}

// SetTip change l'info-bulle (au survol de l'icône).
func (t *Tray) SetTip(s string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s == "" {
		s = t.name
	}
	if s == t.tip {
		return
	}
	t.tip = s
	if !t.shown {
		return
	}
	nid := t.dataLocked()
	nid.UFlags = nifTip | nifShowTip
	pShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (t *Tray) SetTexts(x Texts) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if x.Open != "" {
		t.texts.Open = x.Open
	}
	if x.PauseAll != "" {
		t.texts.PauseAll = x.PauseAll
	}
	if x.ResumeAll != "" {
		t.texts.ResumeAll = x.ResumeAll
	}
	if x.Quit != "" {
		t.texts.Quit = x.Quit
	}
	if x.UpdateNew != "" {
		t.texts.UpdateNew = x.UpdateNew
	}
	if x.UpdateReady != "" {
		t.texts.UpdateReady = x.UpdateReady
	}
}

// Close retire l'icône et ferme la fenêtre invisible (fermeture de l'appli).
func (t *Tray) Close() {
	t.Show(false)
	t.mu.Lock()
	h := t.hwnd
	t.mu.Unlock()
	if h != 0 {
		pPostMessage.Call(uintptr(h), wmTrayQuit, 0, 0)
	}
}

// darkMenus : menus contextuels sombres quand Windows est en mode sombre (Windows 10 1903+).
// Fonctions non documentées d'uxtheme.dll (ordinaux 135 et 136) : sans effet si absentes.
func darkMenus() {
	h, err := windows.LoadLibrary("uxtheme.dll")
	if err != nil {
		return
	}
	if p, err := windows.GetProcAddressByOrdinal(h, 135); err == nil {
		syscall.SyscallN(p, 1) // SetPreferredAppMode(AllowDark)
	}
	if p, err := windows.GetProcAddressByOrdinal(h, 136); err == nil {
		syscall.SyscallN(p) // FlushMenuThemes
	}
}

// Supported : la zone de notification existe sur ce système.
const Supported = true
