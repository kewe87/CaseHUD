package app

import (
	"errors"
	"math"

	"golang.org/x/sys/windows"
)

// osProcessAlive reports whether the process pid is running. A process that may
// not be opened exists. Windows gives the number of an ended process to a new
// one sooner or later; the face of a program that ended then stays until its
// lease runs out, which the new process cannot extend.
func osProcessAlive(pid int) bool {
	if uint64(pid) > math.MaxUint32 {
		return false
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(h)
	event, _ := windows.WaitForSingleObject(h, 0)
	return event != windows.WAIT_OBJECT_0 // signalled = ended
}
