package agent

import (
	"fmt"
	"path"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/locindex"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene/mutate"
)

type screenAssets struct{ sources }

func (r screenAssets) Index() *asset.Index { return r.pl.Index() }
func (r screenAssets) LocaleData(id ids.AssetID) ([]byte, bool) {
	return r.prepared(id, asset.ArtLocales)
}
func (r screenAssets) Audio(id ids.AssetID) ([]byte, bool) { return r.prepared(id, asset.ArtAudio) }

func (s *Session) localeReferences(c *locales.Prepared) (*locindex.Index, error) {
	idx := locindex.New(c)
	budget := 64 << 20
	for _, asset := range s.Pipeline.Assets() {
		switch path.Ext(asset.Path) {
		case ".aedialogue":
			v, err := s.interfaceSource(asset.Path, ".aedialogue")
			if err != nil {
				return nil, err
			}
			budget -= len(v.data)
			if err := idx.Dialogue(v.Path, v.data); err != nil {
				return nil, err
			}
		case ".aeui":
			v, err := s.interfaceSource(asset.Path, ".aeui")
			if err != nil {
				return nil, err
			}
			budget -= len(v.data)
			d, err := uidoc.Parse(v.data, v.Path)
			if err != nil {
				return nil, err
			}
			idx.Screen(v.Path, d)
		case ".aes":
			source, ok := s.sourceOverlay(asset.Path)
			if !ok {
				var err error
				source, err = s.read(asset.Path)
				if err != nil {
					return nil, err
				}
			}
			budget -= len(source)
			if err := idx.Script(asset.Path, source); err != nil {
				return nil, fmt.Errorf("%s: %w", asset.Path, err)
			}
		}
		if budget < 0 {
			return nil, fmt.Errorf("translation dependency scan exceeds 64 MiB")
		}
	}
	return idx, nil
}

func (s *Session) localeGet(a Args) (*Output, error) {
	v, err := s.interfaceSource(a.Str("file"), ".aeloc")
	if err != nil {
		return nil, err
	}
	c, err := locales.Parse(v.data)
	if err != nil {
		return nil, err
	}
	idx, err := s.localeReferences(c)
	if err != nil {
		return nil, err
	}
	type status struct{ Key, Language, State string }
	var problems []status
	for i, e := range c.Entries {
		if idx.Unused(&c.Entries[i]) {
			problems = append(problems, status{Key: e.Key(), State: "unused"})
		}
		for _, lang := range c.Languages {
			t, ok := e.Translations[lang.Tag]
			state := t.State
			if !ok {
				state = "missing"
			} else if e.Stale(lang.Tag, c.Default) {
				state = "stale"
			}
			if state != locales.Ready {
				problems = append(problems, status{e.Key(), lang.Tag, state})
			}
		}
	}
	return &Output{Value: struct {
		interfaceSource
		Table            *locales.Table
		Uses             map[string][]locindex.Use
		Missing, Dynamic []locindex.Use
		Status           []status
	}{v, c.Table, idx.ByID, idx.Missing, idx.Dynamic, problems}}, nil
}

type localeEdit struct{ Op, Key, Domain, Name, Language, Context, Form, Text, State string }

func (op localeEdit) apply(c *locales.Prepared) error {
	switch op.Op {
	case "add":
		return c.Add(op.Domain, op.Name, op.Context, op.Text)
	case "language":
		return c.AddLanguage(op.Language)
	case "rename", "set":
		i, ok := c.Keys[op.Key]
		if !ok {
			return fmt.Errorf("no message %q", op.Key)
		}
		if op.Op == "rename" {
			return c.Rename(i, op.Name)
		}
		if op.State == "" {
			op.State = locales.Ready
		}
		if op.Form == "" {
			op.Form = locales.Other
		}
		return c.Set(i, op.Language, op.Form, op.Text, op.State)
	default:
		return fmt.Errorf("unknown operation %q", op.Op)
	}
}

func (s *Session) localePatch(a Args) (*Output, error) {
	v, err := s.editing(a, ".aeloc")
	if err != nil {
		return nil, err
	}
	ops, err := parseChanges[localeEdit](a.Str("edits"))
	if err != nil {
		return nil, err
	}
	c, err := locales.Parse(v.data)
	if err != nil {
		return nil, err
	}
	out := &Output{Value: v}
	for n, op := range ops {
		change := mutate.Change{Op: op.Op, Node: op.Key, Path: v.Path, After: op.Text}
		if op.Op == "rename" {
			idx, err := s.localeReferences(c)
			if err != nil {
				return nil, err
			}
			if i, ok := c.Keys[op.Key]; ok {
				entry := &c.Entries[i]
				out.Notes = append(out.Notes, fmt.Sprintf("%s stays an alias for %d known uses", entry.Key(), len(idx.ByID[entry.ID])))
				change.Before, change.After = entry.Name, op.Name
			}
		}
		if op.Op == "set" {
			if i, ok := c.Keys[op.Key]; ok {
				form := op.Form
				if form == "" {
					form = locales.Other
				}
				change.Before = c.Entries[i].Translations[op.Language].Forms[form]
			}
		}
		if err = op.apply(c); err != nil {
			return nil, fmt.Errorf("%s edit %d (%s): %w", v.Path, n+1, op.Key, err)
		}
		c, err = locales.Prepare(c.Table)
		if err != nil {
			return nil, err
		}
		out.Changes = append(out.Changes, change)
	}
	after, err := c.Write()
	if err != nil {
		return nil, err
	}
	return s.publishInterface(a, v, after, out)
}

func (s *Session) localeExport(a Args) (*Output, error) {
	v, err := s.interfaceSource(a.Str("file"), ".aeloc")
	if err != nil {
		return nil, err
	}
	c, err := locales.Parse(v.data)
	if err != nil {
		return nil, err
	}
	data, err := c.Export(a.Str("format"), a.Str("language"))
	if err != nil {
		return nil, err
	}
	return &Output{Text: string(data), Value: struct {
		interfaceSource
		Text string
	}{v, string(data)}}, nil
}

func (s *Session) localeImport(a Args) (*Output, error) {
	v, err := s.editing(a, ".aeloc")
	if err != nil {
		return nil, err
	}
	c, err := locales.Parse(v.data)
	if err != nil {
		return nil, err
	}
	var baseline *locales.Table
	if data := a.Str("baseline"); data != "" {
		prior, err := locales.Parse([]byte(data))
		if err != nil {
			return nil, fmt.Errorf("baseline: %w", err)
		}
		baseline = prior.Table
	}
	plan, err := c.Import(a.Str("format"), []byte(a.Str("text")), baseline)
	if err != nil {
		return nil, err
	}
	out := &Output{DryRun: a.Bool("dry-run"), Value: struct {
		interfaceSource
		Diff *locales.Plan
	}{v, plan}}
	for _, ch := range plan.Changes {
		if ch.Action == "skip" {
			continue
		}
		out.Changes = append(out.Changes, mutate.Change{Op: ch.Action, Path: v.Path, Node: ch.Key, After: ch.Locale})
	}
	if out.DryRun {
		return out, nil
	}
	next, err := plan.Apply(c.Table)
	if err != nil {
		return nil, err
	}
	after, err := next.Write()
	if err != nil {
		return nil, err
	}
	return s.publishInterface(a, v, after, out)
}
