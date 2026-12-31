package refactor

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/refs"
)

func Users(p *project.Project, src refs.Source, list []ids.AssetID) []refs.Ref {
	gone := make(map[ids.AssetID]bool, len(list))
	for _, id := range list {
		gone[id] = true
	}
	seen := map[string]bool{}
	var out []refs.Ref
	for _, id := range list {
		for _, r := range refs.Referrers(p, src, id) {
			if (r.Project || !gone[r.Asset]) && !seen[r.Path] {
				seen[r.Path] = true
				out = append(out, r)
			}
		}
	}
	refs.Sort(out)
	return out
}

// Deletion retains the exact source bytes displayed at confirmation for Undo and Redo.
type Deletion struct {
	edits []pipeline.SourceEdit
	ids   []ids.AssetID
}

func PlanDelete(pl *pipeline.Pipeline, list []ids.AssetID) (*Deletion, error) {
	edits, err := pl.DeletionSources(list)
	if err != nil {
		return nil, err
	}
	d := &Deletion{edits: edits, ids: slices.Clone(list)}
	if err := d.check(pl, false); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *Deletion) Revision() string {
	h := sha256.New()
	for _, e := range d.edits {
		fmt.Fprintf(h, "%d:%s:%x\n", len(e.Path), e.Path, sha256.Sum256(e.Before))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (d *Deletion) Paths() []string {
	var files []string
	for _, e := range d.edits {
		files = append(files, e.Path)
	}
	return files
}

func (d *Deletion) Bytes() int64 {
	var n int64
	for _, e := range d.edits {
		n += int64(len(e.Before))
	}
	return n
}

func (d *Deletion) check(pl *pipeline.Pipeline, back bool) error {
	for i, id := range d.ids {
		name := d.edits[2*i].Path
		if back {
			if _, exists := pl.PathOf(id); exists {
				return fmt.Errorf("asset identity already in use: %s", name)
			}
			if _, exists := pl.Lookup(name); exists {
				return fmt.Errorf("asset path already in use: %s", name)
			}
		} else if got, ok := pl.Lookup(name); !ok || got != id {
			return fmt.Errorf("asset identity changed: %s", name)
		}
	}
	for _, edit := range d.edits {
		path := pl.Abs(edit.Path)
		if back {
			continue
		}
		dir, err := os.Stat(filepath.Dir(path))
		if err != nil {
			return err
		}
		if dir.Mode().Perm()&0222 == 0 {
			return fmt.Errorf("cannot modify files in %s", filepath.Dir(edit.Path))
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0222 == 0 {
			return fmt.Errorf("%s is not a writable source file", edit.Path)
		}
	}
	return nil
}

func (d *Deletion) Apply(pl *pipeline.Pipeline, back bool) (*pipeline.Batch, error) {
	if err := d.check(pl, back); err != nil {
		return nil, err
	}
	return pl.ApplySources(d.edits, back)
}

func Delete(pl *pipeline.Pipeline, list []ids.AssetID) (*pipeline.Batch, error) {
	d, err := PlanDelete(pl, list)
	if err != nil {
		return nil, err
	}
	return d.Apply(pl, false)
}

func (d *Deletion) Backup(root, dir string) error {
	if !filepath.IsLocal(dir) {
		return fmt.Errorf("invalid deletion backup path")
	}
	edits := make([]Edit, 0, len(d.edits))
	for _, e := range d.edits {
		edits = append(edits, Edit{Path: e.Path, Before: e.Before})
	}
	return backupEdits(filepath.Join(root, filepath.FromSlash(dir)), edits)
}
