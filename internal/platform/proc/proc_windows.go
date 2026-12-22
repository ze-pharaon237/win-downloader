package proc

import (
	"syscall"
	"time"
)

// CPUTime : temps CPU (noyau + utilisateur) consommé par le processus depuis son lancement.
// 0 si Windows ne répond pas.
func CPUTime() time.Duration {
	h, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0
	}
	var created, exited, kernel, user syscall.Filetime
	if syscall.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return 0
	}
	ticks := func(f syscall.Filetime) int64 { return int64(f.HighDateTime)<<32 | int64(f.LowDateTime) } // unités de 100 ns
	return time.Duration((ticks(kernel) + ticks(user)) * 100)
}
