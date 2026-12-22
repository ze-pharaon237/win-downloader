//go:build !windows

package proc

import (
	"syscall"
	"time"
)

// CPUTime : temps CPU (noyau + utilisateur) consommé par le processus depuis son lancement.
func CPUTime() time.Duration {
	var ru syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &ru) != nil {
		return 0
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}
