package project

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// WriteAtomic flushes a temporary file before rename on native systems; it is not CAS and does not guarantee directory power-loss durability.
func WriteAtomic(abs string, data []byte) error {
	return writeAtomic(abs, data, 0644, nil)
}

// WriteChecked preserves permissions and compares the original again immediately before rename.
func WriteChecked(abs string, before, after []byte) error {
	info, err := os.Lstat(abs)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0222 == 0 {
		return fmt.Errorf("%s is not writable", abs)
	}
	return writeAtomic(abs, after, info.Mode().Perm(), func() error {
		latest, err := os.Lstat(abs)
		if err != nil {
			return err
		}
		if !os.SameFile(info, latest) || latest.Mode() != info.Mode() {
			return fmt.Errorf("%s changed after preview", abs)
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return err
		}
		if !bytes.Equal(data, before) {
			return fmt.Errorf("%s changed after preview", abs)
		}
		return nil
	})
}

func writeAtomic(abs string, data []byte, mode os.FileMode, beforeRename func() error) error {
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
	if err := tmp.Chmod(mode); err != nil {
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
	if beforeRename != nil {
		if err := beforeRename(); err != nil {
			os.Remove(name)
			return err
		}
	}
	if err := os.Rename(name, abs); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
