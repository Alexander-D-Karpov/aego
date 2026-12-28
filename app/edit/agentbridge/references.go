package agentbridge

import (
	"errors"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/refs"
)

func (b *Bridge) AssetReferences(id ids.AssetID, outgoing bool) ([]agent.HitView, error) {
	b.cfg.References.Refresh()
	if err := b.cfg.References.CheckAnalysis(id); err != nil {
		return nil, err
	}
	var hits []refs.Hit
	var err error
	if outgoing {
		hits, err = b.cfg.References.Requires(id)
	} else {
		hits = b.cfg.References.Find(id)
	}
	var out []agent.HitView
	for _, h := range hits {
		v := agent.ReferenceView(h.Hit)
		v.Dirty = h.Dirty
		out = append(out, v)
	}
	return out, err
}

func (b *Bridge) ReplaceReferences(from, to ids.AssetID, expected string, dry bool) (*agent.Output, error) {
	svc := b.cfg.References
	job, err := svc.Begin(from, to)
	if err != nil {
		return nil, err
	}
	rev, err := job.Preview()
	if err != nil {
		return nil, err
	}
	if expected != "" && rev != expected {
		return nil, errors.New("references changed after preview")
	}
	out := &agent.Output{DryRun: dry, Revision: rev}
	if dry {
		for _, file := range job.Files {
			out.Notes = append(out.Notes, "would write "+file)
		}
		for _, doc := range job.Docs {
			out.Notes = append(out.Notes, "would edit open "+doc)
		}
		if job.Project {
			out.Notes = append(out.Notes, "would set mainScene")
		}
		return out, nil
	}
	if err := job.Rewrite(); err != nil {
		return nil, err
	}
	if err := svc.Finish(job); err != nil {
		return nil, err
	}
	for _, doc := range job.Docs {
		out.Notes = append(out.Notes, "edited open "+doc)
	}
	if len(job.Docs) > 0 {
		if d := b.scene(job.Docs[0]); d != nil {
			label, _ := d.History.Top()
			b.note(d, label)
		}
	}
	if len(job.Changed()) > 0 {
		out.Notes = append(out.Notes, "originals in "+job.Backup)
	}
	out.Files = job.Changed()
	return out, nil
}

func (b *Bridge) PlanAssetDeletion(id ids.AssetID) (agent.AssetDeletion, error) {
	return b.cfg.References.PlanDelete([]ids.AssetID{id})
}
