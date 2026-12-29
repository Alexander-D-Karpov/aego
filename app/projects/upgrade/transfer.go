//go:build !js

package upgrade

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/vfs/osfs"
)

func flush(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func safeDestination(src, dest string) error {
	if dest == "" {
		return os.ErrInvalid
	}
	a, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	b, err := filepath.EvalSymlinks(filepath.Dir(dest))
	if err != nil {
		return err
	}
	a, err = filepath.Abs(a)
	if err != nil {
		return err
	}
	b, err = filepath.Abs(b)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(a, b); err == nil && filepath.IsLocal(rel) {
		return errors.New("choose a destination outside the project")
	}
	return nil
}

func create(root *os.Root, name string, mode os.FileMode, write func(io.Writer) error) error {
	if err := root.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = write(f)
	if err == nil {
		err = f.Chmod(mode.Perm())
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return flush(filepath.Join(root.Name(), filepath.Dir(name)))
}

func copyInputs(ctx context.Context, src string, dest *os.Root, plan *Plan, convert bool) error {
	r, err := os.OpenRoot(src)
	if err != nil {
		return err
	}
	defer r.Close()
	buf := make([]byte, 128<<10)
	for _, f := range plan.Inputs {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := create(dest, f.Path, f.Mode, func(w io.Writer) error {
			if convert && f.Path == project.FileName {
				_, err := w.Write(plan.result)
				return err
			}
			_, err := copyFile(ctx, r, f, w, buf)
			return err
		})
		if err != nil {
			return fmt.Errorf("copy %s: %w", f.Path, err)
		}
	}
	if err := flush(dest.Name()); err != nil {
		return err
	}
	return verifyInputs(ctx, dest.Name(), plan, convert)
}

func verifyInputs(ctx context.Context, root string, p *Plan, converted bool) error {
	files, _, err := inventory(ctx, root)
	if err != nil {
		return err
	}
	expected := slices.Clone(p.Inputs)
	if converted {
		for i, f := range expected {
			if f.Path == project.FileName {
				expected[i].SHA = p.After
				expected[i].Bytes = int64(len(p.result))
			}
		}
	}
	for i := 0; i < max(len(expected), len(files)); i++ {
		switch {
		case i >= len(files):
			return fmt.Errorf("missing input %s", expected[i].Path)
		case i >= len(expected):
			return fmt.Errorf("unexpected input %s", files[i].Path)
		case expected[i] != files[i]:
			return fmt.Errorf("inputs changed at %s (expected %s), review the plan again", files[i].Path, expected[i].Path)
		}
	}
	return nil
}

func validate(ctx context.Context, dir string) error {
	p, err := project.Load(dir)
	if err != nil {
		return err
	}
	if p.Native {
		return errors.New("native modules require their project build and a matching registry")
	}
	var problems bytes.Buffer
	if err := projects.Verify(p, &problems); err != nil {
		return fmt.Errorf("%w: %s", err, problems.String())
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ws, err := projects.OpenWorkspace(p, "", true)
	if err != nil {
		return err
	}
	imps, err := run.Importers(ws)
	if err != nil {
		return err
	}
	if n := projects.CheckAssets(p, imps, pipeline.MetaReadOnly, &problems); n != 0 {
		return fmt.Errorf("asset validation failed: %s", problems.String())
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.MainScene.IsZero() {
		game, err := run.Open(p, run.Config{Headless: true, NoProfile: true, Logger: log.Nop(), FrameTime: 1.0 / 60})
		if err != nil {
			return err
		}
		defer game.Close()
		driver := game.Driver()
		for range 30 {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !game.Engine.Step(driver) {
				if err := game.Engine.Err(); err != nil {
					return err
				}
				return errors.New("project stopped before the startup check completed")
			}
		}
		return game.Engine.Err()
	}
	return nil
}

// This is a lower bound. Temporary imports, directory blocks and concurrent writes still need space.
func requireSpace(dir string, needed int64, available func(string) (uint64, error)) error {
	free, err := available(dir)
	if errors.Is(err, errors.ErrUnsupported) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check space in %s: %w", dir, err)
	}
	if needed < 0 || uint64(needed) > free {
		return fmt.Errorf("not enough space in %s: need at least %d bytes, %d available", dir, needed, free)
	}
	return nil
}

func prepare(ctx context.Context, src, dest string, plan *Plan, convert bool) error {
	if err := safeDestination(src, dest); err != nil {
		return err
	}
	size := plan.BackupBytes
	if convert {
		size = plan.CopyBytes
	}
	if err := requireSpace(filepath.Dir(dest), size, osfs.AvailableBytes); err != nil {
		return err
	}
	err := osfs.PublishDirectory(ctx, dest, func(tmp *os.Root) error {
		if err := copyInputs(ctx, src, tmp, plan, convert); err != nil {
			return err
		}
		if convert {
			if err := validate(ctx, tmp.Name()); err != nil {
				return err
			}
			if err := verifyInputs(ctx, tmp.Name(), plan, true); err != nil {
				return err
			}
		}
		return verifyInputs(ctx, src, plan, false)
	})
	if err != nil {
		return err
	}
	return flush(filepath.Dir(dest))
}

// Copy builds a verified sibling and leaves all source files alone.
func Copy(ctx context.Context, src, dest, id string) error {
	plan, err := Preview(ctx, src)
	if err != nil {
		return err
	}
	if id != plan.ID {
		return errors.New("project or converters changed, review the plan again")
	}
	return prepare(ctx, src, dest, plan, true)
}

// Backup publishes the manifest alongside a separate, byte-exact source tree.
func Backup(ctx context.Context, src, dest, id string) error {
	return backup(ctx, src, dest, id, osfs.AvailableBytes)
}

func backup(ctx context.Context, src, dest, id string, available func(string) (uint64, error)) error {
	if err := safeDestination(src, dest); err != nil {
		return err
	}
	plan, err := Preview(ctx, src)
	if err != nil {
		return err
	}
	if id != plan.ID {
		return errors.New("project or converters changed, review the plan again")
	}
	manifest, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	manifest = append(manifest, '\n')
	if len(manifest) > maxManifest {
		return errors.New("backup manifest exceeds the verification limit")
	}
	if err := requireSpace(filepath.Dir(dest), plan.BackupBytes+int64(len(manifest)), available); err != nil {
		return err
	}
	err = osfs.PublishDirectory(ctx, dest, func(tmp *os.Root) error {
		if err := tmp.Mkdir("original", 0700); err != nil {
			return err
		}
		original, err := tmp.OpenRoot("original")
		if err != nil {
			return err
		}
		defer original.Close()
		if err := copyInputs(ctx, src, original, plan, false); err != nil {
			return err
		}
		if err := create(tmp, "plan.json", 0600, func(w io.Writer) error { _, err := w.Write(manifest); return err }); err != nil {
			return err
		}
		if err := flush(tmp.Name()); err != nil {
			return err
		}
		return verifyInputs(ctx, src, plan, false)
	})
	if err != nil {
		return err
	}
	return flush(filepath.Dir(dest))
}
