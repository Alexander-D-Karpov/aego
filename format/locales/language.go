// Package locales defines authored translation tables and pure text formatting.
package locales

import (
	"fmt"
	"slices"
	"strings"
)

const Auto = "auto"

func alpha(s string) bool {
	for _, b := range []byte(s) {
		if b < 'a' || b > 'z' {
			return false
		}
	}
	return len(s) > 0
}
func digits(s string) bool {
	for _, b := range []byte(s) {
		if b < '0' || b > '9' {
			return false
		}
	}
	return len(s) > 0
}

// Canonical accepts language[-Script][-REGION][-variant...] without extension subtags.
func Canonical(s string) (string, error) {
	if len(s) > 80 {
		return "", fmt.Errorf("locale tag exceeds 80 bytes")
	}
	a := strings.Split(strings.ToLower(strings.ReplaceAll(s, "_", "-")), "-")
	bad := func() (string, error) { return "", fmt.Errorf("invalid language tag %q", s) }
	if len(a[0]) < 2 || len(a[0]) > 8 || !alpha(a[0]) || a[0] == Auto {
		return bad()
	}
	switch a[0] {
	case "iw":
		a[0] = "he"
	case "in":
		a[0] = "id"
	case "ji":
		a[0] = "yi"
	}
	i := 1
	if i < len(a) && len(a[i]) == 4 && alpha(a[i]) {
		a[i] = strings.ToUpper(a[i][:1]) + a[i][1:]
		i++
	}
	if i < len(a) && (len(a[i]) == 2 && alpha(a[i]) || len(a[i]) == 3 && digits(a[i])) {
		a[i] = strings.ToUpper(a[i])
		i++
	}
	for ; i < len(a); i++ {
		p := a[i]
		if len(p) > 8 || len(p) < 4 || len(p) == 4 && !digits(p[:1]) || slices.Contains(a[:i], p) {
			return bad()
		}
		for _, c := range p {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
				return bad()
			}
		}
	}
	return strings.Join(a, "-"), nil
}
func Base(lang string) string { b, _, _ := strings.Cut(lang, "-"); return b }
func RTL(lang string) bool {
	base, rest, _ := strings.Cut(lang, "-")
	script, _, _ := strings.Cut(rest, "-")
	if len(script) == 4 {
		switch script {
		case "Arab", "Hebr", "Thaa", "Syrc", "Nkoo", "Adlm":
			return true
		}
		return false
	}
	switch base {
	case "ar", "he", "fa", "ur", "ps", "yi", "dv":
		return true
	}
	return false
}

type Language struct {
	Tag      string
	Fallback []string `json:",omitempty"`
	Fonts    []string `json:",omitempty"`
}

type Graph struct {
	languages  map[string]Language
	defaultTag string
}

// Do not silently discard an explicit script, or change the likely script of Chinese.
func parent(tag string) string {
	i := strings.LastIndexByte(tag, '-')
	if i < 0 {
		return ""
	}
	p, s := tag[:i], tag[i+1:]
	if len(s) == 4 && alpha(strings.ToLower(s)) {
		return ""
	}
	if p == "zh" {
		switch s {
		case "TW", "HK", "MO":
			return "zh-Hant"
		case "CN", "SG":
			return "zh-Hans"
		}
	}
	return p
}

func graph(t *Table) (Graph, error) {
	g := Graph{languages: map[string]Language{}}
	var err error
	if len(t.Languages) == 0 || len(t.Languages) > 128 {
		return g, fmt.Errorf("expected 1..128 languages")
	}
	if t.Default, err = Canonical(t.Default); err != nil {
		return g, err
	}
	g.defaultTag = t.Default
	for i := range t.Languages {
		l := &t.Languages[i]
		if l.Tag, err = Canonical(l.Tag); err != nil {
			return g, err
		}
		if g.Has(l.Tag) {
			return g, fmt.Errorf("duplicate locale %s", l.Tag)
		}
		if len(l.Fallback) > 32 || len(l.Fonts) > 16 {
			return g, fmt.Errorf("too many fallbacks or fonts for %s", l.Tag)
		}
		for j, x := range l.Fallback {
			if l.Fallback[j], err = Canonical(x); err != nil {
				return g, err
			}
			if slices.Contains(l.Fallback[:j], l.Fallback[j]) {
				return g, fmt.Errorf("%s repeated fallback %s", l.Tag, x)
			}
		}
		g.languages[l.Tag] = *l
	}
	if !g.Has(t.Default) {
		return g, fmt.Errorf("project default %s is not enabled", t.Default)
	}
	seen := map[string]byte{}
	var visit func(string) error
	visit = func(tag string) error {
		if tag == "" || seen[tag] == 2 {
			return nil
		}
		if seen[tag] == 1 {
			return fmt.Errorf("locale fallback cycle at %s", tag)
		}
		seen[tag] = 1
		for _, x := range g.languages[tag].Fallback {
			if !g.Has(x) {
				return fmt.Errorf("%s fallback %s is not enabled", tag, x)
			}
			if err := visit(x); err != nil {
				return err
			}
		}
		if err := visit(parent(tag)); err != nil {
			return err
		}
		seen[tag] = 2
		return nil
	}
	for _, l := range t.Languages {
		if err := visit(l.Tag); err != nil {
			return g, err
		}
	}
	return g, nil
}

func (g Graph) Has(tag string) bool       { _, ok := g.languages[tag]; return ok }
func (g Graph) Fonts(tag string) []string { return slices.Clone(g.languages[tag].Fonts) }
func (g Graph) Chain(pref string, platform []string) ([]string, error) {
	var result []string
	seen := map[string]bool{}
	var visit func(string)
	visit = func(tag string) {
		if tag == "" || seen[tag] {
			return
		}
		seen[tag] = true
		if l, ok := g.languages[tag]; ok {
			result = append(result, tag)
			for _, next := range l.Fallback {
				visit(next)
			}
		}
		visit(parent(tag))
	}
	if pref == Auto || pref == "" {
		for _, s := range platform {
			s, _, _ = strings.Cut(s, ".")
			if t, err := Canonical(s); err == nil {
				visit(t)
			}
			if len(result) > 0 {
				break
			}
		}
	} else {
		t, err := Canonical(pref)
		if err != nil {
			return nil, err
		}
		visit(t)
	}
	visit(g.defaultTag)
	return result, nil
}
