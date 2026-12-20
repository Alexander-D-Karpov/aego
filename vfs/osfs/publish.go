//go:build !js

package osfs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

// PublishFile creates the final name only after flushing. A competing writer keeps its own file.
func PublishFile(ctx context.Context, dest string, encode func(*os.File) error) (err error) {
	if err = available(ctx, dest); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(dest), ".aego-publish-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer func() { err = errors.Join(err, os.Remove(name)) }()
	defer func() {
		if f != nil {
			_ = f.Close()
		}
	}()
	err = encode(f)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	f = nil
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Link(name, dest)
}

func available(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if path == "" {
		return os.ErrInvalid
	}
	if _, err := os.Lstat(path); err == nil {
		return &os.PathError{Op: "publish", Path: path, Err: os.ErrExist}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// PublishDirectory stages its files beside the target. The root is valid only during the callback.
func PublishDirectory(ctx context.Context, dest string, encode func(*os.Root) error) (err error) {
	if err = available(ctx, dest); err != nil {
		return err
	}
	dest = filepath.Clean(dest)
	dir, err := os.MkdirTemp(filepath.Dir(dest), ".aego-publish-*")
	if err != nil {
		return err
	}
	defer func() {
		if dir != "" {
			err = errors.Join(err, os.RemoveAll(dir))
		}
	}()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	err = func() (result error) {
		defer func() { result = errors.Join(result, root.Close()) }()
		return encode(root)
	}()
	if err != nil {
		return err
	}
	if err = available(ctx, dest); err != nil {
		return err
	}
	if err = os.Rename(dir, dest); err != nil {
		return err
	}
	dir = ""
	return nil
}
