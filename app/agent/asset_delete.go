package agent

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/project/refactor"
)

type AssetDeletion interface {
	Paths() []string
	Revision() string
	Bytes() int64
	Apply() error
}

type deletionHost interface {
	PlanAssetDeletion(id ids.AssetID) (AssetDeletion, error)
}

type diskDeletion struct {
	*refactor.Deletion
	session *Session
	backup  string
}

func (d *diskDeletion) Apply() error {
	s := d.session
	if err := s.writable(); err != nil {
		return err
	}
	d.backup = refactor.BackupDir(time.Now())
	if err := d.Backup(s.Project.Root, d.backup); err != nil {
		return err
	}
	if _, err := d.Deletion.Apply(s.Pipeline, false); err != nil {
		return err
	}
	s.reload()
	return nil
}

func (s *Session) planDeletion(id ids.AssetID) (AssetDeletion, error) {
	if host, ok := s.host.(deletionHost); ok {
		return host.PlanAssetDeletion(id)
	}
	if s.host != nil {
		return nil, errors.New("the editor has no deletion service")
	}
	plan, err := refactor.PlanDelete(s.Pipeline, []ids.AssetID{id})
	if err != nil {
		return nil, err
	}
	return &diskDeletion{Deletion: plan, session: s}, nil
}

func (s *Session) assetDelete(a Args) (*Output, error) {
	id, err := s.asset(a.Str("asset"))
	if err != nil {
		return nil, err
	}
	rel := s.label(id)
	users, err := s.references(id, false)
	if err != nil {
		return nil, err
	}
	if !a.Bool("force") && len(users) > 0 {
		var names []string
		for _, u := range users {
			names = append(names, u.Path)
		}
		return nil, errors.New(rel + " is referenced by " + strings.Join(names, ", ") + "; pass --force to delete it anyway")
	}
	job, err := s.planDeletion(id)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(users)
	if err != nil {
		return nil, err
	}
	rev := sha256.Sum256([]byte(job.Revision() + s.Project.Revision() + string(raw)))
	out := &Output{DryRun: a.Bool("dry-run"), Revision: fmt.Sprintf("%x", rev), Value: map[string]any{"paths": job.Paths(), "sourceBytes": job.Bytes(), "users": users}}
	if a.Has("revision") && a.Str("revision") != out.Revision {
		return nil, errors.New("assets or references changed after preview")
	}
	if out.DryRun {
		out.Notes = []string{"would delete " + rel + " and its metadata"}
		return out, nil
	}
	if err := job.Apply(); err != nil {
		return nil, err
	}
	out.Files = job.Paths()
	out.Notes = []string{"deleted " + rel + ", its id stays in the graveyard for refs missing"}
	if disk, ok := job.(*diskDeletion); ok {
		out.Notes = append(out.Notes, "originals in "+disk.backup)
	}
	return out, nil
}
