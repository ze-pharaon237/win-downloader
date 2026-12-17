package dialog

import (
	"os"
	"syscall"
	"unsafe"
)

// Fatal affiche une boîte de dialogue native puis quitte : sur Windows une appli GUI n'a pas de console.
func Fatal(title, msg string) {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(msg)
	const mbIconError = 0x10
	syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").
		Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), mbIconError)
	os.Exit(1)
}
