package projectedit

import (
	"errors"
	"maps"

	"go.akarpov.ru/aego/editor/core/history"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/project"
)

// Snapshot holds only participating owners. The document itself also keeps unknown blocks.
type Snapshot struct {
	Document *project.Project
	Sections map[string]any
	Defaults map[settings.Key]schema.Value
}

type Update struct {
	Name          string
	Project       *project.Project
	Sections      *module.Sections
	Store         *settings.Store
	Before, After Snapshot
	Reconfigure   func() error
	Changed       func()
}

func (e *Update) Label() string             { return e.Name }
func (*Update) Merge(history.Command) bool  { return false }
func (e *Update) Do(history.Target) error   { return e.publish(e.Before, e.After) }
func (e *Update) Undo(history.Target) error { return e.publish(e.After, e.Before) }

func (e *Update) publish(from, to Snapshot) error {
	expected := from.Document.Revision()
	if e.Project.Revision() != expected {
		return project.ErrChanged
	}
	// Refuse known disk conflicts before calling any live owner. Commit checks again before rename.
	if err := e.Project.CheckCurrent(); err != nil {
		return err
	}
	if e.Store != nil && !maps.EqualFunc(e.Store.ProjectValues(), from.Defaults, settings.Equal) {
		return project.ErrChanged
	}
	changes := make(map[string]any, len(to.Sections))
	for _, s := range e.Sections.List() {
		v, ok := to.Sections[s.ID]
		if !ok {
			continue
		}
		live, _ := e.Sections.Get(s.ID)
		if !e.Sections.Same(s.ID, live, from.Sections[s.ID]) {
			return project.ErrChanged
		}
		copy, err := e.Sections.Copy(s.ID, v)
		if err != nil {
			return err
		}
		changes[s.ID] = copy
	}
	attempted := false
	save := func() error {
		if e.Reconfigure != nil && len(changes) > 0 {
			attempted = true
			if err := e.Reconfigure(); err != nil {
				return err
			}
		}
		next := *to.Document
		return e.Project.Commit(&next, expected)
	}
	err := e.Sections.Publish(changes, func() error {
		if e.Store != nil {
			return e.Store.PublishProject(to.Defaults, save)
		}
		return save()
	})
	if err == nil && e.Changed != nil {
		e.Changed()
	}
	if err != nil && attempted {
		return errors.Join(err, e.Reconfigure())
	}
	return err
}

func transition(t history.Target, apply func(history.Target) error) (func() (bool, error), error) {
	return func() (bool, error) {
		err := apply(t)
		return err == nil, err
	}, nil
}

func (e *Update) PrepareUndo(t history.Target) (func() (bool, error), error) {
	return transition(t, e.Undo)
}
func (e *Update) PrepareRedo(t history.Target) (func() (bool, error), error) {
	return transition(t, e.Do)
}
func (e *Edit) PrepareUndo(t history.Target) (func() (bool, error), error) {
	return transition(t, e.Undo)
}
func (e *Edit) PrepareRedo(t history.Target) (func() (bool, error), error) {
	return transition(t, e.Do)
}
