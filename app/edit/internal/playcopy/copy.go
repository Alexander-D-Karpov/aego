// Package playcopy isolates playtests from live editor files and imported artifacts.
package playcopy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.akarpov.ru/aego/project"
)

func Write(root, dst string, overlay map[string][]byte, fixtures bool) error {
	return WriteContext(context.Background(), root, dst, overlay, fixtures)
}

func WriteContext(ctx context.Context, root, dst string, overlay map[string][]byte, fixtures bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	src, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := os.OpenRoot(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	total := int64(0)
	count := 0
	put := func(rel string, r io.Reader) error {
		if !fs.ValidPath(rel) {
			return errors.New("invalid play input path")
		}
		name := filepath.FromSlash(rel)
		if err := out.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return err
		}
		if count++; count > 25000 {
			return errors.New("too many play inputs")
		}
		f, err := out.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		n, err := CopyFile(ctx, f, r, (512<<20)-total+1)
		e := f.Close()
		total += n
		if total > 512<<20 {
			return errors.New("isolated play inputs exceed 512 MiB")
		}
		if err != nil {
			return err
		}
		return e
	}
	dirs := project.DefaultDirs
	if fixtures {
		dirs = append(append([]string(nil), dirs...), "tests/ui", "tests/scenarios", "tests/golden")
	}
	for _, dir := range dirs {
		err = fs.WalkDir(src.FS(), dir, func(rel string, d fs.DirEntry, e error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if e != nil {
				if rel == dir && errors.Is(e, fs.ErrNotExist) {
					return nil
				}
				return e
			}
			if d.IsDir() {
				return nil
			}
			if _, replaced := overlay[rel]; replaced {
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("unsupported linked or special play input: %s", rel)
			}
			f, err := src.Open(filepath.FromSlash(rel))
			if err != nil {
				return err
			}
			defer f.Close()
			return put(rel, f)
		})
		if err != nil {
			return err
		}
	}
	for rel, buf := range overlay {
		if rel != project.FileName {
			ok := false
			for _, dir := range dirs {
				if strings.HasPrefix(rel, dir+"/") {
					ok = true
					break
				}
			}
			if !ok {
				return fmt.Errorf("unsaved input is outside the project's source folders: %s", rel)
			}
		}
		if err := put(rel, bytes.NewReader(buf)); err != nil {
			return err
		}
	}
	return nil
}

// CopyFile checks cancellation between bounded reads, including for large recorded clips.
func CopyFile(ctx context.Context, dst io.Writer, src io.Reader, limit int64) (int64, error) {
	return io.Copy(dst, cancellable{ctx, io.LimitReader(src, limit)})
}

type cancellable struct {
	ctx    context.Context
	source io.Reader
}

func (r cancellable) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(buf[:min(len(buf), 64<<10)])
}
