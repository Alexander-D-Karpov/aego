// Package projectedit changes a module section of project.aego as a History step (D342).
package projectedit

import (
	"bytes"

	"go.akarpov.ru/aego/editor/core/history"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
)

// Edit is a History step that replaces one module section of project.aego and the live value; Undo puts the old block back (D342).
type Edit struct {
	Name        string
	Project     *project.Project
	Sections    *module.Sections
	ID          string
	After       *aetext.Node
	Changed     func()
	Reconfigure func() error
	before      *aetext.Node
	done        bool
}

func (e *Edit) Label() string {
	return e.Name
}

func (e *Edit) heads() []string {
	if d, ok := e.Sections.Desc(e.ID); ok {
		return d.Heads()
	}
	return []string{e.ID}
}

func (e *Edit) current() *aetext.Node {
	for _, h := range e.heads() {
		if b := e.Project.Block(h); b != nil {
			return b.Clone()
		}
	}
	return nil
}

func (e *Edit) Do(history.Target) error {
	if !e.done {
		e.before, e.done = e.current(), true
	}
	return e.put(e.before, e.After)
}

func (e *Edit) Undo(history.Target) error {
	return e.put(e.After, e.before)
}

func (e *Edit) Merge(history.Command) bool {
	return false
}

func (e *Edit) put(expected, n *aetext.Node) error {
	current := e.current()
	if (current == nil) != (expected == nil) || (current != nil && !bytes.Equal(aetext.Write(current), aetext.Write(expected))) {
		return project.ErrChanged
	}
	before, err := e.Sections.Decode(e.ID, current)
	if err != nil {
		return err
	}
	v, err := e.Sections.Decode(e.ID, n)
	if err != nil {
		return err
	}
	if n != nil {
		n = n.Clone()
	}
	next := *e.Project
	next.ReplaceBlock(n, e.heads()...)
	change := Update{Project: e.Project, Sections: e.Sections, Reconfigure: e.Reconfigure,
		Before: Snapshot{Document: e.Project, Sections: map[string]any{e.ID: before}},
		After:  Snapshot{Document: &next, Sections: map[string]any{e.ID: v}}}
	if err := change.Do(nil); err != nil {
		return err
	}
	if e.Changed != nil {
		e.Changed()
	}
	return nil
}

var _ history.Command = (*Edit)(nil)
