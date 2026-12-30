package export

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/runtime/bundle"
)

var publishing sync.Mutex

type destination struct {
	path                    string
	parent, initial, staged os.FileInfo
	digest                  [32]byte
	preserve                bool
}

func (j *job) ctx() context.Context {
	if j.opt.Context != nil {
		return j.opt.Context
	}
	return context.Background()
}

func resolved(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	suffix := ""
	for {
		value, err := filepath.EvalSymlinks(path)
		if err == nil {
			return filepath.Join(value, suffix), nil
		}
		if !os.IsNotExist(err) || filepath.Dir(path) == path {
			return "", err
		}
		suffix = filepath.Join(filepath.Base(path), suffix)
		path = filepath.Dir(path)
	}
}

// File.Stat captures the Windows file ID now, before another directory can take this path.
func directoryIdentity(path string) (os.FileInfo, error) {
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Stat()
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("expected an export directory")
	}
	return info, nil
}

func (j *job) inspectDestination() (*destination, error) {
	if err := j.ctx().Err(); err != nil {
		return nil, err
	}
	out, err := resolved(j.out)
	if err != nil {
		return nil, err
	}
	p := j.p
	root, err := resolved(p.Root)
	if err != nil {
		return nil, err
	}
	if inside(out, root) {
		return nil, errs.New(errs.VFSBadPath, "the output directory must not contain the project")
	}
	for _, source := range []string{p.AssetsDir(), p.ScenesDir(), p.ScriptsDir(), p.PrefabsDir(), p.NativeDir(), filepath.Join(p.Root, ".aego")} {
		dir, err := resolved(source)
		if err != nil {
			return nil, err
		}
		if inside(dir, out) {
			return nil, errs.New(errs.VFSBadPath, "the output directory must not be inside a project source folder")
		}
	}
	d := &destination{path: out}
	parent := filepath.Dir(out)
	for {
		st, err := directoryIdentity(parent)
		if err == nil {
			if parent == filepath.Dir(out) {
				d.parent = st
			}
			break
		}
		if !os.IsNotExist(err) || parent == filepath.Dir(parent) {
			return nil, err
		}
		parent = filepath.Dir(parent)
	}
	info, err := os.Lstat(j.out)
	switch {
	case os.IsNotExist(err):
	case err != nil:
		return nil, err
	case !info.IsDir():
		return nil, errors.New("export destination must be a directory, not a file or symlink")
	default:
		d.initial, err = directoryIdentity(out)
		if err != nil {
			return nil, err
		}
		entries, err := os.ReadDir(out)
		if err != nil {
			return nil, err
		}
		if len(entries) > 0 {
			manifest, err := readExport(out)
			if err != nil || manifest.AppID != j.opt.Application.AppID || manifest.Module != p.Module || manifest.Game != p.Name || manifest.Target != j.t.String() || manifest.Profile != j.profile || manifest.Binary != j.rel(j.l.binary()) {
				return nil, errs.New(errs.ProjectExists, "this folder does not belong to the selected game and build profile. Choose another output directory")
			}
			if manifest.Payload == "" {
				d.preserve = true
			} else if digest, err := buildSeal(j.ctx(), out, true); err != nil || manifest.Payload != hex.EncodeToString(digest[:]) {
				return nil, errors.New("the previous export has changed. Choose a new output directory to preserve local files")
			}
		}
		d.digest, err = buildSeal(j.ctx(), out, false)
		if err != nil {
			return nil, err
		}
	}
	return d, nil
}
func (j *job) stage() (*destination, error) {
	d, err := j.inspectDestination()
	if err != nil {
		return nil, err
	}
	parent := filepath.Dir(d.path)
	if d.parent == nil {
		if err := os.MkdirAll(parent, 0755); err != nil {
			return nil, err
		}
		d.parent, err = directoryIdentity(parent)
		if err != nil {
			return nil, err
		}
	}
	tmp, err := os.MkdirTemp(parent, ".aego-build-*")
	if err != nil {
		return nil, err
	}
	d.staged, err = directoryIdentity(tmp)
	if err != nil {
		return nil, err
	}
	j.out = tmp
	j.l = layoutFor(j.t, tmp, j.p)
	if err := os.MkdirAll(j.l.data, 0755); err != nil {
		d.discard(j)
		return nil, err
	}
	return d, nil
}

func (d *destination) owns(path string) bool {
	if path == "" || d.staged == nil {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && os.SameFile(info, d.staged)
}

func (d *destination) discard(j *job) {
	if d.owns(j.out) {
		_ = os.RemoveAll(j.out)
	}
}

func readExport(out string) (*bundle.Export, error) {
	file := filepath.Join(out, bundle.ExportFile)
	st, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > 4<<20 {
		return nil, errors.New("invalid export manifest")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return bundle.DecodeExport(data, file)
}

func (d *destination) publish(j *job) error {
	publishing.Lock()
	defer publishing.Unlock()
	if err := j.ctx().Err(); err != nil {
		return err
	}
	if !d.owns(j.out) || filepath.Dir(j.out) != filepath.Dir(d.path) || j.out == d.path {
		return errors.New("invalid export candidate")
	}
	if p, err := os.Stat(filepath.Dir(d.path)); err != nil || !os.SameFile(p, d.parent) {
		return errors.New("output parent changed during export")
	}
	if path, err := resolved(j.rep.Out); err != nil || path != d.path {
		return errors.New("output path changed during export")
	}
	now, err := os.Lstat(d.path)
	if d.initial == nil {
		if !os.IsNotExist(err) {
			return errors.New("another writer created the export destination")
		}
		return os.Rename(j.out, d.path)
	}
	if err != nil || !os.SameFile(now, d.initial) {
		return errors.New("export destination replaced during build")
	}
	digest, err := buildSeal(j.ctx(), d.path, false)
	if err != nil || digest != d.digest {
		return errors.New("export destination changed during build")
	}
	if err := j.ctx().Err(); err != nil {
		return err
	}
	backup, err := os.MkdirTemp(filepath.Dir(d.path), ".aego-previous-*")
	if err != nil {
		return err
	}
	old := filepath.Join(backup, filepath.Base(d.path))
	if err := os.Rename(d.path, old); err != nil {
		_ = os.Remove(backup)
		return err
	}
	err = j.ctx().Err()
	if err == nil {
		err = os.Rename(j.out, d.path)
	}
	if err != nil {
		if restore := os.Rename(old, d.path); restore != nil {
			return errors.Join(err, fmt.Errorf("previous output retained at %s: %w", old, restore))
		}
		_ = os.Remove(backup)
		return err
	}
	if d.preserve {
		j.rep.Previous = old
		return nil
	}
	if err := os.RemoveAll(backup); err != nil {
		j.rep.Previous = backup
	}
	return nil
}
