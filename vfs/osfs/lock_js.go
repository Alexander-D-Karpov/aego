//go:build js

package osfs

import (
	"errors"
	"os"
)

// Browser asset storage has its own transaction. A browser cannot hold a host index lock or authorize disk source publication and recovery.
func LockShared(f *os.File) error {
	return LockExclusive(f)
}

func LockExclusive(*os.File) error {
	return errors.New("host source transactions are unavailable in a browser")
}

func Unlock(*os.File) {}

// SingleLink checks the open handle before resuming writes to an existing file.
func SingleLink(f *os.File) bool {
	return false
}
