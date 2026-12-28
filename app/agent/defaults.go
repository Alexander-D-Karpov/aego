package agent

import (
	"errors"
	"fmt"
	"strings"

	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/defaults"
	"go.akarpov.ru/aego/scene/mutate"
)

type defaultHost interface {
	ProjectSettings() *settings.Store
	ApplyDefaults(next *project.Project, expected, label string) error
}

type projectValue struct {
	Schema    *settingSchema `json:"schema,omitempty"`
	Compare   *projectValue  `json:"compare,omitempty"`
	Effective string         `json:"effective"`
	Source    string         `json:"source"`
	Explicit  string         `json:"explicit,omitempty"`
}

func (s *Session) defaultsStore(secs *module.Sections) (*settings.Store, error) {
	if s.host != nil {
		if h, ok := s.host.(defaultHost); ok && h.ProjectSettings() != nil {
			return h.ProjectSettings(), nil
		}
		return nil, errors.New("project settings are unavailable in this editor")
	}
	st, err := s.Modules.NewSettings()
	if err != nil {
		return nil, err
	}
	st.SetNames(secs.Names)
	st.Freeze()
	st.LoadProject(s.Project.Settings, project.FileName)
	if ds := st.Diagnostics(); len(ds) > 0 {
		return nil, errors.New(ds[0].Message)
	}
	return st, nil
}

func valuesFor(l defaults.Layer) (map[string]projectValue, []string, error) {
	r, err := l.Resolve()
	if err != nil {
		return nil, nil, err
	}
	values := map[string]projectValue{}
	st := l.Store
	st.Each(func(k settings.Key, d *settings.Desc) {
		if !d.Flags.Has(settings.Project) || d.Flags.Has(settings.Transient) || st.ProjectLocked(k) {
			return
		}
		value := projectValue{Effective: st.EditText(k, d.Default), Source: "default"}
		if v, ok := r.Values[k]; ok {
			value.Effective = st.EditText(k, v)
			value.Source = r.Origins[k]
		}
		if v, ok := l.Explicit(k); ok {
			value.Explicit = aetext.FormatValue(v)
		}
		values[d.ID] = value
	})
	return values, r.Unavailable, nil
}

// The agent sees the project layers only. The editor's profile and session never enter a proposal.
func (s *Session) projectDefaults(a Args, secs *module.Sections, write bool) (*Output, error) {
	st, err := s.defaultsStore(secs)
	if err != nil {
		return nil, err
	}
	id := a.Str("layer")
	if id == "project" {
		id = ""
	}
	p := s.Project
	rev := p.Revision()
	l := defaults.Layer{Project: p.Clone(), Store: st, Base: st.ProjectSource(p.Settings), ID: id}
	before, unavailable, err := valuesFor(l)
	if err != nil {
		return nil, err
	}
	out := &Output{Revision: rev}
	for _, name := range unavailable {
		out.Notes = append(out.Notes, "Unavailable setting "+name)
	}
	if !write {
		if err = s.describeDefaults(a, l, before); err != nil {
			return nil, err
		}
		out.Value = before
		var text strings.Builder
		st.Each(func(_ settings.Key, d *settings.Desc) {
			if v, ok := before[d.ID]; ok {
				fmt.Fprintf(&text, "%s = %s (%s)\n", d.ID, v.Effective, v.Source)
				if v.Compare != nil {
					fmt.Fprintf(&text, "    %s = %s (%s)\n", a.Str("compare"), v.Compare.Effective, v.Compare.Source)
				}
				if v.Schema != nil {
					fmt.Fprintf(&text, "    %s %s · %s v%d · %s\n", v.Schema.Kind, v.Schema.Unit, v.Schema.Owner, v.Schema.Version, strings.Join(v.Schema.Script, ", "))
				}
			}
		})
		out.Text = text.String()
		return out, nil
	}
	field := a.Str("field")
	cur, ok := before[field]
	if !ok {
		return nil, fmt.Errorf("no editable project setting %q", field)
	}
	if a.Has("revision") && a.Str("revision") != rev {
		return nil, fmt.Errorf("%w. %s now has %q from %s at %s. Preview the change again with this revision", project.ErrChanged, field, cur.Effective, cur.Source, rev)
	}
	k := st.Key(field)
	switch {
	case a.Has("value") == a.Bool("reset"):
		return nil, errors.New("supply exactly one value or reset")
	case a.Bool("reset"):
		l.Inherit(k)
	default:
		if len(a.Str("value")) > 64<<10 {
			return nil, errors.New("setting exceeds 64 KiB")
		}
		raw, err := aetext.ParseValue([]byte(a.Str("value")), field)
		if err != nil {
			return nil, err
		}
		v, err := st.DecodeOverride(k, raw)
		if err != nil {
			return nil, err
		}
		if err = l.Put(k, v); err != nil {
			return nil, err
		}
	}
	next := l.Project
	if id == "" {
		next.Settings = st.ProjectNode(l.Base)
	}
	if err = next.CheckOverrides(); err != nil {
		return nil, err
	}
	after, _, err := valuesFor(l)
	if err != nil {
		return nil, err
	}
	node := "defaults"
	if id != "" {
		node += "." + id
	}
	st.Each(func(_ settings.Key, d *settings.Desc) {
		old, updated := before[d.ID], after[d.ID]
		if old.Explicit != updated.Explicit {
			out.Changes = append(out.Changes, mutate.Change{Op: "project-set", Node: node, Path: d.ID, Before: old.Explicit, After: updated.Explicit})
		}
	})
	out.Value = after[field]
	out.DryRun = a.Bool("dry-run")
	if out.DryRun || len(out.Changes) == 0 {
		return out, nil
	}
	if s.host != nil {
		if err = s.host.(defaultHost).ApplyDefaults(next, rev, "Set "+node+"."+field); err != nil {
			return nil, err
		}
	} else {
		if err = s.writable(); err != nil {
			return nil, err
		}
		if err = p.Commit(next, rev); err != nil {
			return nil, err
		}
		out.Files = []string{project.FileName}
	}
	out.Revision = p.Revision()
	return out, nil
}
