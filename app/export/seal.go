package export

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs/pakfs"
)

// Agent launches verify all executable, data and web files, not only the manifest.
func Seal(dir string) ([32]byte, error) {
	return walkExport(context.Background(), dir, nil, false, true)
}

func VerifiedCopy(dir string, want [32]byte) (string, error) {
	tmp, err := os.MkdirTemp("", "aego-export-")
	if err != nil {
		return "", err
	}
	target, err := os.OpenRoot(tmp)
	if err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	got, err := walkExport(context.Background(), dir, target, false, true)
	target.Close()
	if err == nil && got != want {
		err = errors.New("export contents changed; export again before launch")
	}
	if err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	return tmp, nil
}

func buildSeal(ctx context.Context, dir string, payload bool) ([32]byte, error) {
	return walkExport(ctx, dir, nil, payload, false)
}

type sealWriter struct {
	io.Writer
	ctx context.Context
}

func (w sealWriter) Write(b []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.Writer.Write(b)
}

func walkExport(ctx context.Context, dir string, dst *os.Root, payload, agent bool) ([32]byte, error) {
	var sum [32]byte
	clean, err := filepath.Abs(dir)
	if err != nil {
		return sum, err
	}
	info, err := os.Lstat(clean)
	if err != nil {
		return sum, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return sum, errors.New("export directory was replaced by a symlink or is not a directory")
	}
	// System paths such as /var on macOS may have symlinked ancestors.
	actual, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return sum, err
	}
	root, err := os.OpenRoot(actual)
	if err != nil {
		return sum, err
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil {
		return sum, err
	}
	if !os.SameFile(info, opened) {
		return sum, errors.New("export directory changed during verification")
	}
	maxFiles, maxBytes := pakfs.MaxEntries*2, int64(pakfs.MaxTotalUncompressed)*2
	if agent {
		maxFiles, maxBytes = 32768, 1<<30
	}
	var count int
	var total int64
	h := sha256.New()
	buf := make([]byte, 64<<10)
	err = fs.WalkDir(root.FS(), ".", func(name string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." || payload && name == bundle.ExportFile {
			return nil
		}
		count++
		if count > maxFiles {
			return fmt.Errorf("export exceeds %d files", maxFiles)
		}
		rel := filepath.FromSlash(name)
		mode := de.Type()
		if mode&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink in export: %s", name)
		}
		if de.IsDir() {
			if !agent {
				var header [16]byte
				binary.LittleEndian.PutUint32(header[:4], uint32(len(name)))
				binary.LittleEndian.PutUint32(header[4:8], uint32(os.ModeDir))
				h.Write(header[:])
				io.WriteString(h, name)
			}
			if dst != nil {
				return dst.Mkdir(rel, 0700)
			}
			return nil
		}
		if !mode.IsRegular() {
			return fmt.Errorf("non-regular export file: %s", name)
		}
		f, err := root.Open(rel)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > maxBytes-total {
			return fmt.Errorf("invalid file or export exceeds %d bytes", maxBytes)
		}
		total += info.Size()
		var header [16]byte
		binary.LittleEndian.PutUint32(header[:4], uint32(len(name)))
		bits := info.Mode().Perm()
		if agent {
			bits &= 0111
		}
		binary.LittleEndian.PutUint32(header[4:8], uint32(bits))
		binary.LittleEndian.PutUint64(header[8:], uint64(info.Size()))
		h.Write(header[:])
		io.WriteString(h, name)
		var writer io.Writer = h
		var out *os.File
		if dst != nil {
			out, err = dst.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600|info.Mode().Perm()&0111)
			if err != nil {
				return err
			}
			writer = io.MultiWriter(h, out)
		}
		n, err := io.CopyBuffer(sealWriter{writer, ctx}, io.LimitReader(f, info.Size()+1), buf)
		if out != nil {
			if e := out.Close(); err == nil {
				err = e
			}
		}
		if err != nil {
			return err
		}
		if n != info.Size() {
			return errors.New("export changed during verification")
		}
		return nil
	})
	if err == nil {
		copy(sum[:], h.Sum(nil))
	}
	return sum, err
}
