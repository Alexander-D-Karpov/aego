package refs

import (
	"crypto/sha256"
	"errors"
	"fmt"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/history"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/refactor"
)

type fieldEdit struct {
	node ids.NodeID
	t    schema.TypeID
	f    schema.FieldID
	v    schema.Value
}
type openEdit struct {
	doc     *document.SceneDocument
	version uint64
	path    string
	changes []fieldEdit
}
type Job struct {
	preview, projectRevision string
	read                     func(string) ([]byte, error)

	From, To            ids.AssetID
	Docs, Files         []string
	Backup              string
	Project             bool
	plan                *refactor.Replacement
	startups            project.StartupEdit
	owner               *Service
	root                string
	abs                 func(string) string
	revision            uint64
	graphRevision       graphStamp
	live                []openEdit
	sources             []pipeline.SourceEdit
	changed             []string
	prepared, committed bool
}

func (s *Service) Begin(from, to ids.AssetID) (*Job, error) {
	pl := s.ctx.Pipeline
	if pl == nil || s.ctx.Project == nil {
		return nil, errors.New("asset pipeline is not available")
	}
	if s.ctx.Docs.InPlay() {
		return nil, errors.New("stop Play before replacing references")
	}
	if err := refactor.CheckReplace(pl, from, to); err != nil {
		return nil, err
	}
	j := &Job{From: from, To: to, owner: s, read: pl.SourceBytes, projectRevision: s.ctx.Project.Revision(), root: s.ctx.Project.Root, abs: pl.Abs, Backup: refactor.BackupDir(s.Now()), revision: pl.Revision()}
	refs := s.Referrers(from)
	j.graphRevision = s.stamp(from)
	if err := s.CheckAnalysis(from); err != nil {
		return nil, err
	}
	for _, r := range refs {
		if r.Kind == asset.ArtScript {
			return nil, errors.New(i18n.Tr("editor.references.script_edit", "Review the lookup in {path} in Code before replacing references.", i18n.Str("path", r.Path)))
		}
		if r.Project {
			if err := refactor.CheckStartupReplacement(pl, to); err != nil {
				return nil, err
			}
			j.Project = true
			j.startups = s.ctx.Project.PlanStartupEdit(from, to)
			continue
		}
		d := s.ctx.Docs.Find(r.Path)
		if d == nil {
			j.Files = append(j.Files, r.Path)
			continue
		}
		if !d.History.CanStartLinked() {
			return nil, fmt.Errorf("%s is being edited", d.Path)
		}
		part := openEdit{doc: d, path: d.Path, version: d.History.Version()}
		var invalid error
		s.walk(d, isAsset(from), true, func(id ids.NodeID, td *schema.TypeDescriptor, fd *schema.FieldDescriptor, _ string, v schema.Value) {
			if invalid != nil {
				return
			}
			if fd.Flags.Has(schema.FlagReadOnly) {
				invalid = fmt.Errorf("%s.%s is read-only", td.FullName, fd.Name)
				return
			}
			if next, ok := rewrite(v, swapAsset(from, to)); ok {
				if err := d.Props.Validate(td.ID, fd.ID, next); err != nil {
					invalid = err
					return
				}
				part.changes = append(part.changes, fieldEdit{id, td.ID, fd.ID, next})
			}
		})
		if invalid != nil {
			return nil, invalid
		}
		if len(part.changes) == 0 {
			return nil, fmt.Errorf("cannot safely replace an indirect or inherited reference in %s", d.Path)
		}
		if len(part.changes) > 0 {
			j.live = append(j.live, part)
			j.Docs = append(j.Docs, d.Path)
		}
	}
	j.plan = &refactor.Replacement{From: from, To: to, Project: j.Project, Files: j.Files}
	return j, j.check()
}

func (j *Job) revisionOf(edits []refactor.Edit) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s/%d/%d", j.plan.Revision(j.projectRevision, edits), j.revision, j.graphRevision.version)
	for _, part := range j.live {
		fmt.Fprintf(h, "/%q/%d/%d", part.path, part.doc.ID, part.version)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Preview only reads the planned participants. A later approval is bound to these exact inputs.
func (j *Job) Preview() (string, error) {
	edits, err := j.plan.ReadEdits(j.read)
	if err != nil {
		return "", err
	}
	if len(edits) != len(j.Files) {
		return "", errors.New("some references are indirect or have changed")
	}
	j.preview = j.revisionOf(edits)
	return j.preview, nil
}

// Rewrite prepares private source edits on the worker. Only Finish can publish the batch.
func (j *Job) Rewrite() error {
	if j.prepared {
		return errors.New("reference edits already prepared")
	}
	edits, err := j.plan.ReadEdits(j.read)
	if err != nil {
		return err
	}
	if len(edits) != len(j.Files) || j.preview != "" && j.preview != j.revisionOf(edits) {
		return errors.New("reference sources changed after preview")
	}
	sources, err := refactor.PrepareSources(j.root, j.abs, j.Backup, edits)
	if err != nil {
		return err
	}
	j.sources = sources
	j.prepared = true
	return nil
}

func (j *Job) Changed() []string { return j.changed }

func (j *Job) check() error {
	ctx := j.owner.ctx
	if ctx.Project == nil || ctx.Project.Root != j.root || ctx.Pipeline == nil || ctx.Docs.InPlay() {
		return errors.New("project or Play state changed")
	}
	if !j.committed && j.projectRevision != ctx.Project.Revision() {
		return project.ErrChanged
	}
	if !j.committed && j.revision != ctx.Pipeline.Revision() {
		return errors.New("project imports changed during replacement")
	}
	for _, p := range j.live {
		if ctx.Docs.Find(p.path) != p.doc || !j.committed && p.doc.History.Version() != p.version {
			return fmt.Errorf("%s changed during replacement", p.path)
		}
	}
	for _, path := range j.Files {
		if ctx.Docs.Find(path) != nil {
			return fmt.Errorf("%s is now open", path)
		}
		if script := ctx.Docs.Script(path); script != nil && script.Dirty() {
			return fmt.Errorf("%s has unsaved edits", path)
		}
		for _, doc := range ctx.Docs.AssetDocuments() {
			if doc.Path == path && doc.Dirty() {
				return fmt.Errorf("%s has unsaved edits", path)
			}
		}
	}
	return nil
}

func (j *Job) publish(back bool) error {
	if err := j.check(); err != nil {
		return err
	}
	ctx := j.owner.ctx
	from, to := j.From, j.To
	if back {
		from, to = to, from
	}
	if !back && !to.IsZero() {
		if err := refactor.CheckReplace(ctx.Pipeline, from, to); err != nil {
			return err
		}
	}
	var batch *pipeline.Batch
	if len(j.sources) != 0 {
		var err error
		batch, err = ctx.Pipeline.ApplySources(j.sources, back)
		if err != nil {
			return err
		}
	}
	if j.Project {
		if err := j.startups.Apply(ctx.Project, back); err != nil {
			if len(j.sources) != 0 {
				_, rollback := ctx.Pipeline.ApplySources(j.sources, !back)
				return errors.Join(err, rollback)
			}
			return err
		}
	}
	j.committed = true
	ctx.ApplyBatch(batch)
	return nil
}

func (s *Service) Finish(j *Job) error {
	if j == nil || j.owner != s || !j.prepared || j.committed {
		return errors.New("invalid or expired reference edit")
	}
	if err := j.check(); err != nil {
		return err
	}
	if !s.current(j.graphRevision) {
		return errors.New("document references changed during replacement")
	}
	if len(j.live) == 0 {
		if len(j.sources) == 0 && !j.Project {
			return nil
		}
		if err := s.Files.ReplaceSources(j.publish); err != nil {
			return err
		}
	} else {
		txs := make([]*history.Transaction, 0, len(j.live))
		defer func() {
			if !j.committed {
				for _, tx := range txs {
					tx.Abort()
				}
			}
		}()
		for _, p := range j.live {
			h := p.doc.History
			if !h.CanStartLinked() {
				return fmt.Errorf("%s is being edited", p.path)
			}
			tx := h.Begin(i18n.Tr("editor.history.replace_references", "Replace References"))
			txs = append(txs, tx)
			for _, e := range p.changes {
				if err := p.doc.Props.Set(tx, []ids.NodeID{e.node}, e.t, e.f, e.v); err != nil {
					return err
				}
			}
		}
		if err := history.CommitLinked(txs, j.publish); err != nil {
			return err
		}
	}
	for _, e := range j.sources {
		j.changed = append(j.changed, e.Path)
	}
	for i := range j.live {
		j.live[i].changes = nil
	}
	return nil
}

func (s *Service) Replace(from, to ids.AssetID) (*Job, error) {
	j, err := s.Begin(from, to)
	if err != nil {
		return nil, err
	}
	if err := j.Rewrite(); err != nil {
		return j, err
	}
	return j, s.Finish(j)
}
