//go:build windows

package osfs

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

var (
	lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")
	lockFile   = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFile")
	unlockFile = syscall.NewLazyDLL("kernel32.dll").NewProc("UnlockFile")
)

func LockShared(f *os.File) error {
	const failImmediately = 1
	var pos syscall.Overlapped
	ok, _, err := lockFileEx.Call(f.Fd(), failImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&pos)))
	if ok == 0 {
		return err
	}
	return nil
}

func LockExclusive(f *os.File) error {
	ok, _, err := lockFile.Call(f.Fd(), 0, 0, 1, 0)
	if ok == 0 {
		if err == nil || errors.Is(err, syscall.Errno(0)) {
			return errors.New("unable to acquire file lock")
		}
		return err
	}
	return nil
}

func Unlock(f *os.File) { _, _, _ = unlockFile.Call(f.Fd(), 0, 0, 1, 0) }

// SingleLink checks the open handle before resuming writes to an existing file.
func SingleLink(f *os.File) bool {
	var info syscall.ByHandleFileInformation
	return syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info) == nil && info.NumberOfLinks == 1
}
