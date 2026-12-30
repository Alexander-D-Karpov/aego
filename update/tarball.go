package update

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func validVersionDir(name string) bool {
	return name != "" && name != "." && name != ".." && name != "current" && name != "previous" &&
		!strings.ContainsAny(name, "/\\:*")
}

func checkVersion(root, name string) error {
	if !validVersionDir(name) {
		return errors.New("invalid installation directory")
	}
	dir := filepath.Join(root, name)
	for _, path := range []string{dir, filepath.Join(dir, "bin")} {
		if info, err := os.Lstat(path); err != nil || !info.IsDir() {
			return fmt.Errorf("missing installation directory %s", path)
		}
	}
	info, err := os.Lstat(filepath.Join(dir, "bin", "aego"))
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 || info.Size() == 0 {
		return errors.New("missing executable bin/aego")
	}
	return nil
}

// Publish current last so a failed switch can keep the running version.
func (in Install) activateTarball(next, version string) (Applied, error) {
	if err := checkVersion(in.Root, next); err != nil {
		return Applied{}, err
	}
	current := filepath.Join(in.Root, "current")
	previous := filepath.Join(in.Root, "previous")
	old, err := os.Readlink(current)
	if err != nil {
		return Applied{}, err
	}
	if err := checkVersion(in.Root, old); err != nil {
		return Applied{}, err
	}
	prior, err := os.Readlink(previous)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Applied{}, err
	}
	tmp, err := os.MkdirTemp(in.Root, ".aego-switch-*")
	if err != nil {
		return Applied{}, err
	}
	defer os.RemoveAll(tmp)
	replace := func(link, target string) error {
		stage := filepath.Join(tmp, filepath.Base(link))
		if err := os.Symlink(target, stage); err != nil {
			return err
		}
		return os.Rename(stage, link)
	}
	if err := replace(previous, old); err != nil {
		return Applied{}, err
	}
	if err := replace(current, next); err != nil {
		if prior == "" {
			return Applied{}, errors.Join(err, os.Remove(previous))
		}
		return Applied{}, errors.Join(err, replace(previous, prior))
	}
	return Applied{Version: version, Previous: old}, nil
}

func (in Install) applyTarball(file, version string) (Applied, error) {
	if !validVersionDir(version) {
		return Applied{}, errors.New("invalid release version")
	}
	tmp, err := os.MkdirTemp(in.Root, ".aego-unpack-*")
	if err != nil {
		return Applied{}, err
	}
	defer os.RemoveAll(tmp)
	if err := untar(file, tmp); err != nil {
		return Applied{}, err
	}
	top, err := single(tmp)
	if err != nil {
		return Applied{}, err
	}
	if err := checkVersion(tmp, filepath.Base(top)); err != nil {
		return Applied{}, err
	}
	name := version
	if _, err := os.Lstat(filepath.Join(in.Root, name)); err == nil {
		name += ".reinstall." + strings.TrimPrefix(filepath.Base(tmp), ".aego-unpack-")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Applied{}, err
	}
	dest := filepath.Join(in.Root, name)
	if err := os.Rename(top, dest); err != nil {
		return Applied{}, err
	}
	applied, err := in.activateTarball(name, version)
	if err != nil {
		return Applied{}, errors.Join(err, os.RemoveAll(dest))
	}
	return applied, nil
}
