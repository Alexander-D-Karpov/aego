package project

import (
	"errors"

	"go.akarpov.ru/aego/core/ids"
)

func ChangeMainScene(p *Project, before, after ids.AssetID) error {
	if p.MainScene != before {
		return errors.New("the main scene changed; refresh the project settings")
	}
	next := *p
	next.MainScene = after
	return p.Commit(&next, p.Revision())
}

// StartupScenes visits explicit scene references. An empty owner denotes the project default.
func (p *Project) StartupScenes(yield func(buildID string, scene ids.AssetID) bool) {
	if !p.MainScene.IsZero() && !yield("", p.MainScene) {
		return
	}
	for i := range p.Builds {
		b := &p.Builds[i]
		if b.Application.MainScene == "" {
			continue
		}
		if id, err := ids.ParseAssetID(b.Application.MainScene); err == nil && !id.IsZero() && !yield(b.ID, id) {
			return
		}
	}
}

// StartupEdit records the owners being changed so Undo leaves existing uses of the destination alone.
type StartupEdit struct {
	owners   []string
	from, to ids.AssetID
}

func (p *Project) PlanStartupEdit(from, to ids.AssetID) StartupEdit {
	edit := StartupEdit{from: from, to: to}
	for owner, id := range p.StartupScenes {
		if id == from {
			edit.owners = append(edit.owners, owner)
		}
	}
	return edit
}

func (edit StartupEdit) Apply(p *Project, undo bool) error {
	if len(edit.owners) == 0 {
		return ErrChanged
	}
	before, after := edit.from, edit.to
	if undo {
		before, after = after, before
	}
	value := func(id ids.AssetID) string {
		if id.IsZero() {
			return ""
		}
		return id.String()
	}
	next := p.Clone()
	for _, owner := range edit.owners {
		if owner == "" {
			if p.MainScene != before {
				return ErrChanged
			}
			next.MainScene = after
			continue
		}
		found := false
		for i := range next.Builds {
			b := &next.Builds[i]
			if b.ID == owner && b.Application.MainScene == value(before) {
				b.Application.MainScene = value(after)
				found = true
				break
			}
		}
		if !found {
			return ErrChanged
		}
	}
	return p.Commit(next, p.Revision())
}
