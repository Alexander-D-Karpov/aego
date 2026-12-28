//go:build windows

package pipeline

import (
	"errors"
	"syscall"
)

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	// Failure to open a PID is not normally proof of death (access may be denied); only the explicit invalid-PID result permits stale recovery.
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		const errorInvalidParameter syscall.Errno = 87
		return !errors.Is(err, errorInvalidParameter)
	}
	defer syscall.CloseHandle(h)
	status, err := syscall.WaitForSingleObject(h, 0)
	return err != nil || status != syscall.WAIT_OBJECT_0
}
