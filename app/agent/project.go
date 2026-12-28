package agent

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/project/refs"
	"go.akarpov.ru/aego/scene/mutate"
)

func projectCommands() []*Command {
	layer := Arg{Name: "layer", Type: "string", Doc: "defaults only. project, desktop, web or a build ID"}
	return []*Command{
		{Name: "project.main-scene", Doc: "Set an imported scene as the startup scene by project-relative path.", Args: []Arg{argFile}, Write: true, Run: (*Session).mainScene},
		{Name: "project.input-action", Doc: "Create/update one action and add it to a context. Binding strings use the project input syntax. Only an empty initial stack is initialized.", Write: true, Args: []Arg{{Name: "name", Type: "string", Required: true, Pos: true}, {Name: "type", Type: "string", Required: true}, {Name: "bind", Type: "array", Items: map[string]any{"type": "string"}, Required: true}, {Name: "context", Type: "string", Doc: "Gameplay by default"}, {Name: "active", Type: "boolean", Doc: "Add the context to the initial stack if absent"}}, Run: (*Session).inputAction},
		{Name: "project.validate", Doc: "missing assets and nodes, import errors, prefabs and scenes that do not load", Run: (*Session).projectValidate},
		{Name: "project.get", Doc: "module sections of project.aego (physics, …) with their current values",
			Args: []Arg{{Name: "section", Type: "string", Doc: "module section or defaults", Pos: true}, layer,
				{Name: "schema", Type: "boolean", Doc: "include types, limits, script access and owner versions for defaults"},
				{Name: "search", Type: "string", Doc: "filter defaults by key, name or alias"},
				{Name: "compare", Type: "string", Doc: "compare defaults with another layer or build ID"}}, Run: (*Session).projectGet},
		{Name: "project.set", Doc: "set a field of a module section in project.aego, for example physics gravity [0, -15]", Write: true,
			Args: []Arg{{Name: "section", Type: "string", Doc: "section id from project.get", Required: true, Pos: true},
				{Name: "field", Type: "string", Doc: "field name as project.get shows it", Required: true, Pos: true},
				{Name: "value", Type: "string", Doc: `value in project file syntax: 15, [0, -15], Default, "text"`, Pos: true},
				{Name: "reset", Type: "boolean", Doc: "drop the field so the section default applies"}, layer,
				{Name: "revision", Type: "string", Doc: "require this revision from project.get or the preview"}}, Run: (*Session).projectSet},
	}
}

func (s *Session) projectGet(a Args) (*Output, error) {
	secs, err := s.sections()
	if err != nil {
		return nil, err
	}
	only := a.Str("section")
	if only == "defaults" {
		return s.projectDefaults(a, secs, false)
	}
	if a.Has("layer") || a.Has("schema") || a.Has("search") || a.Has("compare") {
		return nil, errors.New("layer, schema, search and compare require section defaults")
	}
	vals := map[string]string{}
	var b strings.Builder
	for _, d := range secs.List() {
		if only != "" && d.ID != only {
			continue
		}
		n, err := secs.Encode(d.ID, nil)
		if err != nil {
			return nil, err
		}
		text := string(aetext.Write(n))
		vals[d.ID] = text
		b.WriteString(text)
		if !strings.HasSuffix(text, "\n") {
			b.WriteString("\n")
		}
	}
	if only != "" && len(vals) == 0 {
		return nil, errors.New("no project section " + only)
	}
	return &Output{Value: vals, Text: b.String(), Revision: s.Project.Revision()}, nil
}

// withField sets, or with drop removes, one field of a section block.
func withField(n *aetext.Node, name string, v aetext.Value, drop bool) {
	out := make([]aetext.Field, 0, len(n.Fields)+1)
	set := false
	for _, f := range n.Fields {
		if f.Name != name {
			out = append(out, f)
			continue
		}
		if !drop && !set {
			out = append(out, aetext.Field{Name: name, Value: v})
			set = true
		}
	}
	if !drop && !set {
		out = append(out, aetext.Field{Name: name, Value: v})
	}
	n.Fields = out
}

func fieldText(n *aetext.Node, name string) string {
	if n == nil {
		return ""
	}
	if v, ok := n.Field(name); ok {
		return mutate.FormatValue(v)
	}
	return ""
}

// projectSet changes one field through the section's codec, so a wrong name or value is refused by the section itself (D342).
func (s *Session) projectSet(a Args) (*Output, error) {
	secs, err := s.sections()
	if err != nil {
		return nil, err
	}
	if a.Str("section") == "defaults" {
		return s.projectDefaults(a, secs, true)
	}
	if a.Has("layer") || a.Has("schema") || a.Has("search") || a.Has("compare") {
		return nil, errors.New("layer, schema, search and compare require section defaults")
	}
	revision := s.Project.Revision()
	id, field := a.Str("section"), a.Str("field")
	desc, ok := secs.Desc(id)
	if !ok {
		return nil, errors.New("no project section " + id + "; project.get lists them")
	}
	cur, err := secs.Encode(id, nil)
	if err != nil {
		return nil, err
	}
	if a.Has("revision") && a.Str("revision") != revision {
		return nil, fmt.Errorf("%w. %s.%s now has %q at %s. Preview the change again with this revision", project.ErrChanged, id, field, fieldText(cur, field), revision)
	}
	n := cur.Clone()
	switch {
	case a.Bool("reset"):
		withField(n, field, aetext.Value{}, true)
	case !a.Has("value"):
		return nil, errors.New("project.set needs a value, or reset")
	default:
		v, err := aetext.ParseValue([]byte(a.Str("value")), field)
		if err != nil {
			return nil, err
		}
		withField(n, field, v, false)
	}
	val, err := secs.Decode(id, n)
	if err != nil {
		return nil, err
	}
	norm, err := secs.Encode(id, val)
	if err != nil {
		return nil, err
	}
	block, err := secs.Node(id, val)
	if err != nil {
		return nil, err
	}
	ch := mutate.Change{Op: "project-set", Node: id, Path: field, Before: fieldText(cur, field), After: fieldText(norm, field)}
	if ch.Before == ch.After {
		return &Output{Revision: revision, Notes: []string{id + "." + field + " already has this value"}}, nil
	}
	out := &Output{Revision: revision, Changes: []mutate.Change{ch}}
	if a.Bool("dry-run") {
		out.DryRun = true
		return out, nil
	}
	if err := s.changeSection(secs, desc, block, val, "Set "+id+"."+field, revision); err != nil {
		return nil, err
	}
	out.Revision = s.Project.Revision()
	if s.host == nil {
		out.Files = []string{project.FileName}
	}
	return out, nil
}

func (s *Session) changeSection(secs *module.Sections, desc *module.Section, block *aetext.Node, val any, label, revision string) error {
	if s.host != nil {
		return s.host.ApplyProject(desc.ID, block, label)
	}
	if err := s.writable(); err != nil {
		return err
	}
	next := *s.Project
	next.ReplaceBlock(block, desc.Heads()...)
	return secs.Publish(map[string]any{desc.ID: val}, func() error { return s.Project.Commit(&next, revision) })
}

func (s *Session) projectValidate(Args) (*Output, error) {
	out := &Output{}
	add := func(err bool, node, msg string) {
		out.Problems = append(out.Problems, mutate.Problem{Error: err, Node: node, Message: msg})
	}
	for _, m := range refs.MissingAssets(s.Project, s.Pipeline) {
		add(true, "", "missing asset "+m.Label())
	}
	for _, m := range refs.MissingNodes(s.Pipeline) {
		add(true, m.Scene+" "+m.Path, m.Owner+"."+m.Field+" references a node that is not in the scene")
	}
	if s.scriptErr != nil {
		add(true, "", "script types: "+s.scriptErr.Error())
	}
	for _, e := range s.libErrs {
		add(true, "", e.Error())
	}
	for _, x := range s.Pipeline.Assets() {
		if x.Error != "" {
			add(true, x.Path, x.Error)
			continue
		}
		if x.Kind != asset.ArtScene && x.Kind != asset.ArtPrefab {
			continue
		}
		src, err := s.read(x.Path)
		if err != nil {
			add(true, x.Path, err.Error())
			continue
		}
		doc, err := mutate.Load(src, x.Path, s.env())
		if err != nil {
			add(true, x.Path, err.Error())
			continue
		}
		for _, p := range doc.Problems {
			add(p.Error, x.Path+" "+p.Node, p.Message)
		}
	}
	errs, warns := 0, 0
	for _, p := range out.Problems {
		if p.Error {
			errs++
		} else {
			warns++
		}
	}
	out.Notes = []string{"project: " + strconv.Itoa(errs) + " error(s), " + strconv.Itoa(warns) + " warning(s)"}
	return out, nil
}
