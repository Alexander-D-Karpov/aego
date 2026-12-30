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

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/vfs/osfs"
)

const maxManifest = 32 << 20

type Status struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Backup  string `json:"backup"`
	Pending string `json:"pending,omitempty"`
}

func Verify(ctx context.Context, backup, id string) (*Plan, error) {
	st, err := os.Lstat(backup)
	if err != nil || !st.IsDir() {
		return nil, errors.New("missing backup directory")
	}
	r, err := os.OpenRoot(backup)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	st, err = r.Lstat("plan.json")
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxManifest {
		return nil, errs.New(errs.FormatInvalid, "missing or invalid backup manifest")
	}
	file, err := r.Open("plan.json")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	saved, err := io.ReadAll(io.LimitReader(file, maxManifest+1))
	if err != nil {
		return nil, err
	}
	var header struct{ Format int }
	if len(saved) > maxManifest || json.Unmarshal(saved, &header) != nil || header.Format < 1 {
		return nil, errs.New(errs.FormatInvalid, "invalid backup manifest")
	}
	if header.Format > planFormat {
		return nil, errs.New(errs.FormatVersion, "unsupported backup plan version")
	}
	pl, err := Preview(ctx, filepath.Join(backup, "original"))
	if err != nil {
		return nil, err
	}
	// Early plans stored the same byte identities without type annotations.
	if header.Format == 1 {
		pl.Format = 1
		for _, s := range pl.Steps {
			for i := range s.Changes {
				c := &s.Changes[i]
				c.BeforeType, c.AfterType = "", ""
			}
		}
		if err := pl.seal(); err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(pl)
	if err != nil {
		return nil, err
	}
	if id != pl.ID || !bytes.Equal(bytes.TrimSpace(saved), data) {
		return nil, errs.New(errs.FormatInvalid, "backup contents, plan or converter version changed")
	}
	return pl, nil
}

func RestoreCopy(ctx context.Context, backup, dest, id string) error {
	plan, err := Verify(ctx, backup, id)
	if err != nil {
		return err
	}
	if err := safeDestination(backup, dest); err != nil {
		return err
	}
	return prepare(ctx, filepath.Join(backup, "original"), dest, plan, false)
}

func Inspect(ctx context.Context, src, backup, id string) (Status, error) {
	pl, err := Verify(ctx, backup, id)
	if err != nil {
		return Status{}, err
	}
	return inspect(ctx, src, backup, pl)
}

func inspect(ctx context.Context, src, backup string, plan *Plan) (Status, error) {
	s := Status{ID: plan.ID, Backup: backup}
	_, raw, err := inventory(ctx, src)
	if err != nil {
		return s, err
	}
	switch hash(raw) {
	case plan.Before:
		s.State = "original"
	case plan.After:
		s.State = "upgraded"
	default:
		return s, errors.New("project.aego changed, restore the backup to a new directory")
	}
	if err := verifyInputs(ctx, src, plan, s.State == "upgraded"); err != nil {
		return s, err
	}
	if plan.Before == plan.After {
		s.State = "compatible"
	}
	for _, op := range []string{"apply", "rollback"} {
		name := filepath.Join(backup, op+".pending")
		if info, err := os.Lstat(name); err == nil {
			if !info.Mode().IsRegular() || info.Size() != int64(len(plan.ID)) || s.Pending != "" {
				return s, errors.New("invalid upgrade journal")
			}
			data, err := os.ReadFile(name)
			if err != nil || string(data) != plan.ID {
				return s, errors.New("upgrade journal belongs to another plan")
			}
			s.Pending = op
		} else if !os.IsNotExist(err) {
			return s, err
		}
	}
	in, err := readIntent(src)
	if err != nil {
		return s, err
	}
	if in.op != "" {
		if err := in.matches(backup, plan.ID); err != nil {
			return s, err
		}
		if s.Pending != "" && s.Pending != in.op {
			return s, errors.New("conflicting upgrade journals")
		}
		s.Pending = in.op
	}
	return s, nil
}

// Apply uses a single source rename. Interrupted publication is resolved from the two reviewed byte digests.
func Apply(ctx context.Context, src, backup, id string, back bool) (Status, error) {
	return apply(ctx, src, backup, id, back, func(string) {})
}

func apply(ctx context.Context, src, backup, id string, back bool, checkpoint func(string)) (Status, error) {
	if err := safeDestination(src, backup); err != nil {
		return Status{}, err
	}
	pl, err := Verify(ctx, backup, id)
	if err != nil {
		return Status{}, err
	}
	status, err := inspect(ctx, src, backup, pl)
	if err != nil || status.State == "compatible" {
		return status, err
	}
	target, op := "upgraded", "apply"
	if back {
		target, op = "original", "rollback"
	}
	if status.Pending != "" && status.Pending != op {
		return status, fmt.Errorf("resume interrupted %s first", status.Pending)
	}
	if status.State == target && status.Pending == "" {
		return status, nil
	}
	if status.State != target {
		for _, f := range pl.Inputs {
			if f.Path == project.FileName && f.Mode.Perm()&0222 == 0 {
				return status, fmt.Errorf("%s: %w", project.FileName, os.ErrPermission)
			}
		}
	}
	p, err := project.Load(src)
	if err != nil {
		return status, err
	}
	if p.Native {
		return status, errors.New("native project requires its own module registry")
	}
	// The scratch project has no shared cache, save profile or paths into the original.
	scratch, err := os.MkdirTemp(filepath.Dir(backup), ".aego-upgrade-")
	if err != nil {
		return status, err
	}
	defer os.RemoveAll(scratch)
	original := filepath.Join(backup, "original")
	staged := filepath.Join(scratch, "check")
	if err := prepare(ctx, original, staged, pl, !back); err != nil {
		return status, err
	}
	if back {
		if err := validate(ctx, staged); err != nil {
			return status, err
		}
	}
	after, err := os.ReadFile(filepath.Join(staged, project.FileName))
	if err != nil {
		return status, err
	}
	if err := os.RemoveAll(scratch); err != nil {
		return status, err
	}
	checkpoint("validated")
	err = pipeline.WithProjectWrite(p, func() error {
		if _, err := Verify(ctx, backup, id); err != nil {
			return err
		}
		live, err := inspect(ctx, src, backup, pl)
		if err != nil {
			return err
		}
		if live != status {
			return errors.New("project selection changed during validation")
		}
		before, err := os.ReadFile(p.FilePath())
		if err != nil {
			return err
		}
		oldHash, newHash := pl.Before, pl.After
		if back {
			oldHash, newHash = newHash, oldHash
		}
		if live.State == target {
			oldHash = newHash
		}
		if hash(before) != oldHash || hash(after) != newHash {
			return errors.New("project changed during preparation")
		}
		if live.State != target {
			if err := requireSpace(src, int64(len(after)), osfs.AvailableBytes); err != nil {
				return err
			}
		}
		pending := filepath.Join(backup, op+".pending")
		_, statErr := os.Lstat(pending)
		if statErr != nil && !os.IsNotExist(statErr) {
			return statErr
		}
		if os.IsNotExist(statErr) {
			if err := requireSpace(backup, int64(len(id)), osfs.AvailableBytes); err != nil {
				return err
			}
		}
		checkpoint("before-intent")
		if err := beginIntent(src, backup, id, op); err != nil {
			return err
		}
		checkpoint("marked")
		if os.IsNotExist(statErr) {
			if err := project.WriteAtomic(pending, []byte(id)); err != nil {
				return err
			}
			if err := flush(backup); err != nil {
				return err
			}
		}
		checkpoint("intent")
		if err := ctx.Err(); err != nil {
			return err
		}
		if live.State != target {
			if err := verifyInputs(ctx, src, pl, back); err != nil {
				return err
			}
			checkpoint("before-publish")
			if err := project.WriteChecked(p.FilePath(), before, after); err != nil {
				return err
			}
			checkpoint("published")
		}
		if err := flush(p.Root); err != nil {
			return err
		}
		if err := verifyInputs(ctx, src, pl, !back); err != nil {
			return err
		}
		checkpoint("before-commit")
		if err := os.Rename(pending, filepath.Join(backup, op+".done")); err != nil {
			return err
		}
		checkpoint("recorded")
		if err := flush(backup); err != nil {
			return err
		}
		marker := filepath.Join(src, project.UpgradeMarker)
		if err := os.Remove(marker); err != nil {
			return err
		}
		if err := flush(filepath.Dir(marker)); err != nil {
			return err
		}
		checkpoint("committed")
		status.State, status.Pending = target, ""
		return nil
	})
	return status, err
}
