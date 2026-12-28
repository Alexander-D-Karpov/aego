package projectsettings

import (
	"maps"

	"go.akarpov.ru/aego/editor/core/projectedit"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/ui/core"
)

const (
	CommandUndo = "project_settings.undo"
	CommandRedo = "project_settings.redo"
	Scope       = "project_settings"
)

type state struct {
	drafts map[string]any
	work   *project.Project
	proj   map[es.Key]schema.Value
}

func (p *Panel) Scope() string {
	return Scope
}

func (p *Panel) copyDrafts(src map[string]any) map[string]any {
	out := make(map[string]any, len(src))
	for id, d := range src {
		if c, err := p.d.Sections.Copy(id, d); err == nil {
			out[id] = c
		}
	}
	return out
}

func (p *Panel) capture() state {
	return state{drafts: p.copyDrafts(p.drafts), work: p.work.Clone(), proj: maps.Clone(p.proj)}
}

func (p *Panel) restore(s state) {
	p.drafts = p.copyDrafts(s.drafts)
	p.work = s.work.Clone()
	p.proj = maps.Clone(s.proj)
	p.recheck()
}

func (p *Panel) touch() {
	if !p.gesture {
		p.undo = append(p.undo, p.base)
		p.redo = p.redo[:0]
		p.gesture = true
	}
	p.touched = true
	p.recheck()
}

func (p *Panel) settle(ui *core.Context) {
	if p.gesture && !p.touched && !ui.MouseDown(input.MouseLeft) {
		p.gesture = false
		p.base = p.capture()
	}
	p.touched = false
}

func (p *Panel) CanUndo() bool {
	return p.work != nil && (len(p.undo) > 0 || p.gesture || (!p.dirty && p.saved.CanUndo()))
}

func (p *Panel) CanRedo() bool {
	return p.work != nil && (len(p.redo) > 0 || (!p.dirty && p.saved.CanRedo()))
}

func (p *Panel) Undo() {
	if p.work == nil {
		return
	}
	if p.gesture {
		p.gesture = false
		p.base = p.capture()
	}
	if len(p.undo) == 0 {
		if !p.dirty && p.saved.CanUndo() {
			p.finish(p.saved.Undo())
		}
		return
	}
	s := p.undo[len(p.undo)-1]
	p.undo = p.undo[:len(p.undo)-1]
	p.redo = append(p.redo, p.capture())
	p.restore(s)
	p.base = p.capture()
}

func (p *Panel) Redo() {
	if p.work == nil {
		return
	}
	if len(p.redo) == 0 {
		if !p.dirty && p.saved.CanRedo() {
			p.finish(p.saved.Redo())
		}
		return
	}
	s := p.redo[len(p.redo)-1]
	p.redo = p.redo[:len(p.redo)-1]
	p.undo = append(p.undo, p.capture())
	p.restore(s)
	p.base = p.capture()
}

func (p *Panel) recheck() {
	dirty := p.work.Revision() != p.initial.work.Revision()
	for id, d := range p.drafts {
		if !p.d.Sections.Same(id, p.initial.drafts[id], d) {
			dirty = true
		}
	}
	p.projDirty = !maps.EqualFunc(p.initial.proj, p.proj, es.Equal)
	p.dirty = dirty || p.projDirty
}

func (p *Panel) prepare() (*projectedit.Update, error) {
	next := p.work.Clone()
	step := &projectedit.Update{
		Name: p.Title(), Project: p.d.Project, Sections: p.d.Sections, Reconfigure: p.d.Reconfigure,
		Before: projectedit.Snapshot{Document: p.initial.work, Sections: map[string]any{}},
		After:  projectedit.Snapshot{Document: next, Sections: map[string]any{}},
	}
	for _, s := range p.d.Sections.List() {
		d, ok := p.drafts[s.ID]
		if !ok || p.d.Sections.Same(s.ID, p.initial.drafts[s.ID], d) {
			continue
		}
		n, err := p.d.Sections.Node(s.ID, d)
		if err != nil {
			return nil, err
		}
		next.ReplaceBlock(n, s.Heads()...)
		step.Before.Sections[s.ID] = p.initial.drafts[s.ID]
		step.After.Sections[s.ID] = d
	}
	if st := p.d.Settings; st != nil {
		if p.projDirty {
			next.Settings = st.ProjectNode(p.proj)
		}
		if err := next.CheckOverrides(); err != nil {
			return nil, err
		}
		before, err := st.Resolve(p.initial.proj, p.initial.work.OverrideBlock("desktop"), nil)
		if err != nil {
			return nil, err
		}
		after, err := st.Resolve(p.proj, next.OverrideBlock("desktop"), nil)
		if err != nil {
			return nil, err
		}
		if _, err = st.Resolve(p.proj, next.OverrideBlock("web"), nil); err != nil {
			return nil, err
		}
		for _, b := range next.Builds {
			if block := next.OverrideBlock(b.ID); block != nil {
				target := "desktop"
				if b.Target == "web" {
					target = "web"
				}
				if _, err = st.Resolve(p.proj, next.OverrideBlock(target), block); err != nil {
					return nil, err
				}
			}
		}
		if !maps.EqualFunc(before.Values, after.Values, es.Equal) {
			step.Store = st
			step.Before.Defaults = before.Values
			step.After.Defaults = after.Values
		}
	}
	return step, nil
}

func (p *Panel) review() error {
	if err := p.d.Project.CheckCurrent(); err != nil {
		return err
	}
	if p.initial.work.Revision() != p.d.Project.Revision() {
		return project.ErrChanged
	}
	step, err := p.prepare()
	if err != nil {
		return err
	}
	before, err := p.initial.work.EncodeChecked()
	if err != nil {
		return err
	}
	after, err := step.After.Document.EncodeChecked()
	if err != nil {
		return err
	}
	p.d.Compare(before, after)
	return nil
}
