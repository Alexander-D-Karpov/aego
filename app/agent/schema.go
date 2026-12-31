package agent

import (
	"errors"
	"strings"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/scene/mutate"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/script/abi"
)

type FieldView struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Elem     string   `json:"elem,omitempty"`
	Enum     []string `json:"enum,omitempty"`
	Asset    string   `json:"asset,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	Unit     string   `json:"unit,omitempty"`
	Default  string   `json:"default,omitempty"`
	ReadOnly bool     `json:"readOnly,omitempty"`
	Saved    bool     `json:"saved"`
	Live     bool     `json:"live,omitempty"`
	Doc      string   `json:"doc,omitempty"`
	// Label is the name the Inspector shows, in the requested language.
	Label      string   `json:"label,omitempty"`
	EnumLabels []string `json:"enumLabels,omitempty"`
}

type TypeView struct {
	Name     string      `json:"name"`
	Kind     string      `json:"kind"`
	Display  string      `json:"display,omitempty"`
	Category string      `json:"category,omitempty"`
	Owner    string      `json:"owner,omitempty"`
	Requires []string    `json:"requires,omitempty"`
	Doc      string      `json:"doc,omitempty"`
	Fields   []FieldView `json:"fields,omitempty"`
	Methods  []CallView  `json:"methods,omitempty"`
	Signals  []CallView  `json:"signals,omitempty"`
}

type CallView struct {
	Name string `json:"name"`
	Sig  string `json:"sig"`
	Doc  string `json:"doc,omitempty"`
}

func schemaCommands() []*Command {
	return []*Command{
		{Name: "schema.list", Doc: "component and data types", Args: []Arg{{Name: "kind", Type: "string", Doc: "component, data or all (default)"}}, Run: (*Session).schemaList},
		{Name: "schema.show", Doc: "fields of a type: kind, range, unit, default, flags and docs", Args: []Arg{{Name: "type", Type: "string", Doc: "full name or a unique suffix", Required: true, Pos: true}, {Name: "lang", Type: "string", Doc: "language of the names and docs, such as ru; English when empty"}}, Run: (*Session).schemaShow},
	}
}

func (s *Session) types(kind string) []*schema.TypeDescriptor {
	reg := s.Types.Schema()
	var out []*schema.TypeDescriptor
	if kind == "" || kind == "all" || kind == "component" {
		out = append(out, reg.Components()...)
	}
	if kind == "" || kind == "all" || kind == "data" {
		out = append(out, reg.DataTypes()...)
	}
	return out
}

func kindName(td *schema.TypeDescriptor) string {
	if td.Kind == schema.TypeAsset {
		return "data"
	}
	return "component"
}

func summary(doc string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(doc), "\n")
	return line
}

func (s *Session) schemaList(a Args) (*Output, error) {
	var list []TypeView
	var b strings.Builder
	for _, td := range s.types(a.Str("kind")) {
		if td.Hidden {
			continue
		}
		list = append(list, TypeView{Name: td.FullName, Kind: kindName(td), Display: td.DisplayName, Category: td.Category, Owner: td.Owner, Doc: summary(td.Doc)})
		b.WriteString(td.FullName + "  " + kindName(td) + "  " + summary(td.Doc) + "\n")
	}
	return &Output{Value: list, Text: b.String()}, nil
}

func (s *Session) lookupType(name string) (*schema.TypeDescriptor, error) {
	if td, ok := s.Types.Schema().ByName(name); ok {
		return td, nil
	}
	var found []*schema.TypeDescriptor
	for _, td := range s.types("") {
		if strings.HasSuffix(td.FullName, "."+name) || strings.EqualFold(td.DisplayName, name) {
			found = append(found, td)
		}
	}
	found = schema.PreferProject(found)
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, errors.New("unknown type " + name)
	}
	var names []string
	for _, td := range found {
		names = append(names, td.FullName)
	}
	return nil, errors.New("ambiguous type " + name + ": " + strings.Join(names, ", "))
}

func defaultText(reg *schema.Registry, td *schema.TypeDescriptor, fd *schema.FieldDescriptor) string {
	var v schema.Value
	switch {
	case td.Default != nil:
		fd.Get(td.Default(), &v)
	case td.New != nil:
		fd.Get(td.New(), &v)
	case fd.HasDefault:
		v = fd.Default
	default:
		return ""
	}
	return mutate.FormatValue(sceneio.WriteValue(reg, fd, v))
}

func (s *Session) schemaShow(a Args) (*Output, error) {
	td, err := s.lookupType(a.Str("type"))
	if err != nil {
		return nil, err
	}
	reg := s.Types.Schema()
	lang := a.Str("lang")
	tr := func(key, en string) string { return i18n.Default().In(lang, key, en) }
	v := TypeView{Name: td.FullName, Kind: kindName(td), Display: tr(schema.TypeKey(td), schema.EnglishTitle(td)), Category: td.Category, Owner: td.Owner, Requires: td.Requires, Doc: tr(schema.TypeKey(td)+".doc", td.Doc)}
	var b strings.Builder
	b.WriteString(td.FullName + " (" + kindName(td) + ")")
	if lang != "" {
		b.WriteString("  " + v.Display)
	}
	b.WriteString("\n")
	if d := summary(v.Doc); d != "" {
		b.WriteString(d + "\n")
	}
	for i := range td.Fields {
		fd := &td.Fields[i]
		if fd.Hints.Hidden {
			continue
		}
		f := FieldView{Name: fd.Name, Kind: fd.Kind.String(), Asset: fd.AssetKind, Unit: fd.Hints.Unit, Doc: summary(tr(schema.FieldKey(td, fd)+".doc", fd.Doc)),
			ReadOnly: fd.Flags.Has(schema.FlagReadOnly), Saved: fd.Flags.Has(schema.FlagSerialize), Live: fd.Flags.Has(schema.FlagLive),
			Default: defaultText(reg, td, fd)}
		if fd.Kind == schema.KindList {
			f.Elem = fd.Elem.String()
		}
		for _, e := range fd.Enum {
			f.Enum = append(f.Enum, e.Name)
			if lang != "" && fd.EnumName != "" {
				f.EnumLabels = append(f.EnumLabels, tr(schema.EnumKey(fd.EnumName, e.Name), e.Name))
			}
		}
		if lang != "" {
			f.Label = tr(schema.FieldKey(td, fd), schema.Label(fd))
		}
		if fd.HasMin {
			m := fd.Min
			f.Min = &m
		}
		if fd.HasMax {
			m := fd.Max
			f.Max = &m
		}
		v.Fields = append(v.Fields, f)
		b.WriteString("  " + f.Name)
		if f.Label != "" {
			b.WriteString(" (" + f.Label + ")")
		}
		b.WriteString("  " + f.Kind)
		if f.Default != "" {
			b.WriteString(" = " + f.Default)
		}
		if f.Doc != "" {
			b.WriteString("  — " + f.Doc)
		}
		b.WriteString("\n")
	}
	if s.methods != nil {
		for _, cm := range s.methods.of(td.FullName) {
			v.Methods = append(v.Methods, CallView{Name: cm.Name, Sig: methodSig(cm.Sig, cm.Params), Doc: summary(cm.Doc)})
		}
	}
	for _, sg := range td.Signals {
		params := make([]string, len(sg.Params))
		for i, p := range sg.Params {
			params[i] = p
			if i < len(sg.Names) && sg.Names[i] != "" {
				params[i] = sg.Names[i] + " " + p
			}
		}
		v.Signals = append(v.Signals, CallView{Name: sg.Name, Sig: "(" + strings.Join(params, ", ") + ")", Doc: summary(sg.Doc)})
	}
	for _, sec := range []struct {
		title string
		list  []CallView
	}{{"methods", v.Methods}, {"signals", v.Signals}} {
		if len(sec.list) == 0 {
			continue
		}
		b.WriteString(sec.title + ":\n")
		for _, c := range sec.list {
			b.WriteString("  " + c.Name + c.Sig)
			if c.Doc != "" {
				b.WriteString("  — " + c.Doc)
			}
			b.WriteString("\n")
		}
	}
	return &Output{Value: v, Text: b.String()}, nil
}

func methodSig(sig abi.Signature, names []string) string {
	params := make([]string, len(sig.Params))
	for i, p := range sig.Params {
		params[i] = p.String()
		if i < len(names) && names[i] != "" {
			params[i] = names[i] + " " + params[i]
		}
	}
	out := "(" + strings.Join(params, ", ") + ")"
	if sig.Result.Kind != abi.Void {
		out += " " + sig.Result.String()
	}
	return out
}
