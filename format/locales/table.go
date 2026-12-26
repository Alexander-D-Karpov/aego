package locales

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/ids"
)

const (
	Version   = 1
	MaxSource = 8 << 20
	Ready     = "ready"
	Draft     = "draft"
	Fuzzy     = "fuzzy"
)

type Table struct {
	Version   int
	Default   string
	Languages []Language
	Entries   []Entry
	Media     []Media  `json:",omitempty"`
	Dynamic   []string `json:",omitempty"`
}

type Media struct {
	Kind, Base string
	Variants   map[string]string
	Optional   bool `json:",omitempty"`
}

type Entry struct {
	ID, Domain, Name string
	Context          string   `json:",omitempty"`
	Note             string   `json:",omitempty"`
	Params           []Param  `json:",omitempty"`
	Count            string   `json:",omitempty"`
	Aliases          []string `json:",omitempty"`
	Translations     map[string]Translation
}

type Translation struct {
	State            string
	Source, Revision uint32
	Forms            map[string]string
}

func (e Entry) Key() string {
	k := e.Domain + "." + e.Name
	if e.Context != "" {
		k += "@" + e.Context
	}
	return k
}
func (e Entry) Stale(tag, base string) bool {
	tr, ok := e.Translations[tag]
	return ok && tr.Source != e.Translations[base].Revision
}

type Resource struct {
	ID       ids.AssetID
	Kind     string
	Optional bool
}

type Prepared struct {
	*Table
	Graph     Graph
	Keys      map[string]int
	Resources []Resource
	Patterns  map[string]Pattern
}

func (t *Table) Clone() *Table {
	data, err := json.Marshal(t)
	if err != nil {
		panic(err)
	}
	var next Table
	if err = json.Unmarshal(data, &next); err != nil {
		panic(err)
	}
	return &next
}
func (t *Table) Write() ([]byte, error) {
	b, err := json.MarshalIndent(t, "", "  ")
	if err == nil && len(b) >= MaxSource {
		return nil, fmt.Errorf("translation table exceeds %d bytes", MaxSource)
	}
	return append(b, '\n'), err
}

func Parse(data []byte) (*Prepared, error) {
	if len(data) > MaxSource || !utf8.Valid(data) {
		return nil, fmt.Errorf("invalid UTF-8 or table exceeds %d bytes", MaxSource)
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if err := checkKeys(data); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var t Table
	if err := dec.Decode(&t); err != nil {
		return nil, fmt.Errorf("catalog byte %d: %w", dec.InputOffset(), err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("unexpected data after translation table")
	}
	return Prepare(&t)
}

// Prepare owns its input, canonicalizing tags before constructing immutable indexes.
func Prepare(t *Table) (*Prepared, error) {
	if t == nil || t.Version != Version {
		return nil, fmt.Errorf("expected locale table version %d", Version)
	}
	if len(t.Entries) > 32768 || len(t.Media) > 8192 {
		return nil, fmt.Errorf("too many keys or media")
	}
	g, err := graph(t)
	if err != nil {
		return nil, err
	}
	p := &Prepared{Table: t, Graph: g, Keys: map[string]int{}, Patterns: map[string]Pattern{}}
	for i := range t.Entries {
		e := &t.Entries[i]
		if err = p.check(e, i); err != nil {
			return nil, fmt.Errorf("entry %d %s: %w", i+1, e.Key(), err)
		}
	}
	for _, prefix := range t.Dynamic {
		if !symbol(strings.TrimSuffix(prefix, ".")) {
			return nil, fmt.Errorf("invalid dynamic prefix %q", prefix)
		}
	}
	if err = p.media(); err != nil {
		return nil, err
	}
	return p, nil
}

func symbol(s string) bool {
	if len(s) == 0 || len(s) > 160 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}
func canonicalMap[T any](g Graph, entries map[string]T) (map[string]T, error) {
	m := make(map[string]T, len(entries))
	for raw, tr := range entries {
		tag, err := Canonical(raw)
		if err != nil {
			return nil, err
		}
		if _, dup := m[tag]; dup {
			return nil, fmt.Errorf("duplicate language %s", tag)
		}
		if !g.Has(tag) {
			return nil, fmt.Errorf("locale %s not enabled", tag)
		}
		m[tag] = tr
	}
	return m, nil
}
func (p *Prepared) check(e *Entry, index int) error {
	id, err := ids.ParseNodeID(e.ID)
	if err != nil || id.IsZero() || !symbol(e.Name) || !symbol(e.Domain) || e.Context != "" && !symbol(e.Context) {
		return fmt.Errorf("invalid id, domain, name or context")
	}
	e.ID = id.String()
	for _, k := range append([]string{e.Key(), e.ID}, e.Aliases...) {
		if _, dup := p.Keys[k]; dup || k == "" {
			return fmt.Errorf("duplicate or empty key/alias %s", k)
		}
		p.Keys[k] = index
	}
	if len(e.Params) > 32 {
		return fmt.Errorf("more than 32 parameters")
	}
	params := map[string]Param{}
	for _, a := range e.Params {
		if _, dup := params[a.Name]; dup || !symbol(a.Name) {
			return fmt.Errorf("bad or repeated parameter %s", a.Name)
		}
		switch a.Type {
		case String, Integer, Number, Formatted:
		default:
			return fmt.Errorf("unknown type %s", a.Type)
		}
		params[a.Name] = a
	}
	if e.Count != "" && params[e.Count].Type != Integer && params[e.Count].Type != Number {
		return fmt.Errorf("expected numeric count {%s}", e.Count)
	}
	e.Translations, err = canonicalMap(p.Graph, e.Translations)
	if err != nil {
		return err
	}
	src, ok := e.Translations[p.Default]
	if !ok || src.State != Ready || src.Source != src.Revision {
		return fmt.Errorf("expected current source language %s", p.Default)
	}
	for lang, tr := range e.Translations {
		if tr.Revision == 0 || tr.Source == 0 || tr.State != Ready && tr.State != Draft && tr.State != Fuzzy {
			return fmt.Errorf("%s invalid state or revision", lang)
		}
		if len(tr.Forms) == 0 {
			return fmt.Errorf("%s empty set of forms", lang)
		}
		if lang == p.Default {
			if _, has := tr.Forms[Other]; !has {
				return fmt.Errorf("source needs other form")
			}
		}
		if e.Count != "" {
			if _, err := Cardinal(lang, Int(1)); err != nil {
				return err
			}
		}
		for form, text := range tr.Forms {
			if form != Other && (e.Count == "" || !slices.Contains([]string{"zero", "one", "two", "few", "many"}, form)) {
				return fmt.Errorf("%s unexpected form %q", lang, form)
			}
			if _, ok := p.Patterns[text]; ok && len(params) == 0 && !strings.Contains(text, "{") {
				continue
			}
			pattern, err := compile(text, params)
			if err != nil {
				return fmt.Errorf("%s/%s: %w", lang, form, err)
			}
			p.Patterns[text] = pattern
		}
	}
	return nil
}

func (p *Prepared) media() error {
	resources := map[ids.AssetID]int{}
	add := func(s, kind string, optional bool) error {
		id, err := ids.ParseAssetID(s)
		if err != nil || id.IsZero() || s != id.String() {
			return fmt.Errorf("invalid %s asset id %q", kind, s)
		}
		if j, ok := resources[id]; ok {
			r := &p.Resources[j]
			if r.Kind != kind {
				return fmt.Errorf("%s conflicting types", s)
			}
			r.Optional = r.Optional && optional
		} else {
			resources[id] = len(p.Resources)
			p.Resources = append(p.Resources, Resource{id, kind, optional})
		}
		return nil
	}
	for _, l := range p.Languages {
		for _, id := range l.Fonts {
			if err := add(id, "font", false); err != nil {
				return err
			}
		}
	}
	bases := map[string]bool{}
	for i := range p.Media {
		m := &p.Media[i]
		if bases[m.Base] || m.Kind != "texture" && m.Kind != "voice" && m.Kind != "video" || m.Optional && m.Kind != "voice" {
			return fmt.Errorf("duplicate or invalid localized media %s", m.Base)
		}
		bases[m.Base] = true
		if err := add(m.Base, m.Kind, m.Optional); err != nil {
			return err
		}
		var err error
		m.Variants, err = canonicalMap(p.Graph, m.Variants)
		if err != nil {
			return err
		}
		for _, l := range p.Languages {
			if id, ok := m.Variants[l.Tag]; ok {
				if err = add(id, m.Kind, m.Optional); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (e *Entry) CheckArgs(args Args) error {
	for k, v := range args {
		if !slices.ContainsFunc(e.Params, func(a Param) bool { return a.Name == k }) {
			return fmt.Errorf("%s unknown argument %q", e.Key(), k)
		}
		if err := v.validate(); err != nil {
			return fmt.Errorf("%s {%s}: %w", e.Key(), k, err)
		}
	}
	for _, a := range e.Params {
		v, ok := args[a.Name]
		if !ok && a.Optional && a.Name != e.Count {
			continue
		}
		if v.Type != a.Type && !(a.Type == Number && v.Type == Integer) {
			return fmt.Errorf("%s {%s}: expected %s, got %q", e.Key(), a.Name, a.Type, v.Type)
		}
	}
	return nil
}
