package refactor

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/refs"
)

const RecoveryDir = ".aego/recovery"

type Edit struct {
	ID     ids.AssetID
	Path   string
	Before []byte
	After  []byte
}

type Replacement struct {
	From    ids.AssetID
	To      ids.AssetID
	Project bool
	Files   []string
}

func BackupDir(now time.Time) string {
	return filepath.ToSlash(filepath.Join(RecoveryDir, "refs-"+now.Format("20060102-150405.000000000")))
}

func CheckReplace(src refs.Source, from, to ids.AssetID) error {
	if from.IsZero() {
		return errs.New(errs.EditorCommand, "select an asset to replace")
	}
	if from == to {
		return errs.New(errs.EditorCommand, "an asset cannot replace itself")
	}
	if to.IsZero() {
		return nil
	}
	fe, fok := src.Entry(from)
	te, tok := src.Entry(to)
	if !tok || te.Missing || te.Error != "" {
		return errs.New(errs.EditorCommand, "the replacement is not an imported asset")
	}
	if !fok {
		if old, ok := src.Grave(from); ok {
			fe.Kind, fok = old.Kind, true
		}
	}
	if fok && fe.Kind != "" && fe.Kind != te.Kind {
		return errs.New(errs.EditorCommand, "the replacement is a "+string(te.Kind)+", the references expect a "+string(fe.Kind))
	}
	return nil
}

func CheckStartupReplacement(src refs.Source, to ids.AssetID) error {
	if !to.IsZero() {
		if e, ok := src.Entry(to); !ok || e.Kind != asset.ArtScene {
			return errs.New(errs.EditorCommand, "the startup asset must be a scene")
		}
	}
	return nil
}

func PlanReplace(p *project.Project, src refs.Source, from, to ids.AssetID, skip func(rel string) bool) (*Replacement, error) {
	if err := CheckReplace(src, from, to); err != nil {
		return nil, err
	}
	r := &Replacement{From: from, To: to}
	for _, ref := range refs.Referrers(p, src, from) {
		switch {
		case ref.Project:
			if err := CheckStartupReplacement(src, to); err != nil {
				return nil, err
			}
			r.Project = true
		case skip != nil && skip(ref.Path):
		default:
			r.Files = append(r.Files, ref.Path)
		}
	}
	return r, nil
}

func (r *Replacement) Edits(abs func(string) string) ([]Edit, error) {
	return r.ReadEdits(func(rel string) ([]byte, error) { return os.ReadFile(abs(rel)) })
}

// ReadEdits uses the same bounded reader for editor and headless previews.
func (r *Replacement) ReadEdits(read func(string) ([]byte, error)) ([]Edit, error) {
	old, now := r.From.String(), r.To.String()
	var out []Edit
	for _, rel := range r.Files {
		before, err := read(rel)
		if err != nil {
			return nil, errs.Wrap(err, errs.VFSIO, "cannot read "+rel)
		}
		if !bytes.Contains(before, []byte(old)) {
			continue
		}
		after, err := aetext.ReplaceAssetIDs(before, rel, old, now)
		if err != nil {
			return nil, err
		}
		if bytes.Equal(before, after) {
			continue
		}
		out = append(out, Edit{Path: rel, Before: before, After: after})
	}
	return out, nil
}

func (r *Replacement) Revision(projectRevision string, edits []Edit) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s/%s/%s/%t", projectRevision, r.From, r.To, r.Project)
	for _, e := range edits {
		fmt.Fprintf(h, "/%q/%x/%x", e.Path, sha256.Sum256(e.Before), sha256.Sum256(e.After))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (r *Replacement) Write(root string, abs func(string) string, backup string) ([]string, error) {
	edits, err := r.Edits(abs)
	if err != nil {
		return nil, err
	}
	return WriteEdits(root, abs, backup, edits)
}

func (r *Replacement) ApplyProject(p *project.Project) error {
	if !r.Project || p == nil {
		return nil
	}
	return p.PlanStartupEdit(r.From, r.To).Apply(p, false)
}

func Reimport(pl *pipeline.Pipeline, rels []string) (*pipeline.Batch, error) {
	var list []ids.AssetID
	for _, rel := range rels {
		if id, ok := pl.Lookup(rel); ok {
			list = append(list, id)
		}
	}
	if len(list) == 0 {
		return nil, nil
	}
	return pl.Reimport(list...)
}
