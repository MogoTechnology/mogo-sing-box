//go:build unix

package monitoring

import (
	"syscall"
	"time"
)

// processCPU is the CPU time the process used so far, user and system: of the whole process, so
// a batch's share includes the traffic it carried meanwhile.
func processCPU() (time.Duration, bool) {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		return 0, false
	}
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano()), true
}
