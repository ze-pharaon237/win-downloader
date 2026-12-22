package instance

import (
	"time"

	"golang.org/x/sys/windows"
)

// WaitGone attend, au plus timeout, que le verrou de l'instance uniqueID n'existe plus (instance
// fermée). Renvoie false si elle tourne encore.
func WaitGone(uniqueID string, timeout time.Duration) bool {
	name, err := windows.UTF16PtrFromString(MutexName(uniqueID))
	if err != nil {
		return true
	}
	end := time.Now().Add(timeout)
	for {
		h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, name)
		if err != nil {
			return true // ERROR_FILE_NOT_FOUND : plus personne ne le tient
		}
		windows.CloseHandle(h)
		if time.Now().After(end) {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
}
