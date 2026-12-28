package refs

import (
	"errors"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/assetops"
	"go.akarpov.ru/aego/engine/i18n"
)

type Deletion struct {
	source  *assetops.Deletion
	owner   *Service
	version graphStamp
	project string
	Users   []Ref
	First   ids.AssetID
}

func (d *Deletion) Bytes() int64     { return d.source.Bytes() }
func (d *Deletion) Revision() string { return d.source.Revision() }
func (d *Deletion) Paths() []string  { return d.source.Paths() }

func (s *Service) PlanDelete(list []ids.AssetID) (*Deletion, error) {
	source, err := assetops.PlanDelete(s.ctx, list)
	if err != nil {
		return nil, err
	}
	s.Refresh()
	job := &Deletion{owner: s, source: source, version: s.stamp(list...)}
	if s.ctx.Project != nil {
		job.project = s.ctx.Project.Revision()
	}
	seen := map[string]bool{}
	gone := map[ids.AssetID]bool{}
	for _, id := range list {
		gone[id] = true
	}
	for _, id := range list {
		if err := s.CheckAnalysis(id); err != nil {
			return nil, err
		}
		for _, r := range s.Referrers(id) {
			if seen[r.Path] || !r.Project && gone[r.Asset] {
				continue
			}
			if job.First.IsZero() {
				job.First = id
			}
			seen[r.Path] = true
			job.Users = append(job.Users, r)
		}
	}
	return job, nil
}

func (d *Deletion) Apply() error {
	s := d.owner
	if !s.current(d.version) || s.ctx.Project != nil && d.project != s.ctx.Project.Revision() {
		return errors.New(i18n.Tr("editor.assets.delete_changed", "References changed. Preview the deletion again."))
	}
	return s.Files.Delete(s.ctx, d.source)
}
