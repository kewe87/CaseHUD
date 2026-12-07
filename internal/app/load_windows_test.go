package app

import (
	"time"

	"golang.org/x/sys/windows"
)

// processCPU is the CPU time (user + kernel) this process has used.
func processCPU() time.Duration {
	var c, x, k, u windows.Filetime
	if windows.GetProcessTimes(windows.CurrentProcess(), &c, &x, &k, &u) != nil {
		return 0
	}
	return time.Duration(k.Nanoseconds() + u.Nanoseconds())
}
