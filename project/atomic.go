package project

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// WriteAtomic flushes a temporary file before rename on native systems; it is not CAS and does not guarantee directory power-loss durability.
func WriteAtomic(abs string, data []byte) error {
	dir := filepath.Dir(abs)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".aego-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	var syncErr error
	// Browser/WASI storage adapters do not offer a portable native file flush.
	if runtime.GOOS != "js" && runtime.GOOS != "wasip1" {
		syncErr = tmp.Sync()
	}
	if err := errors.Join(syncErr, tmp.Close()); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, abs); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
