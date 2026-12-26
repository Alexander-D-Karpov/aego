// Package locindex finds references without executing script code.
package locindex

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"text/scanner"

	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/uidoc"
)

type Use struct {
	Path, Element, Field, Key string
	Line                      int
}
type Index struct {
	Catalog          *locales.Prepared
	ByID             map[string][]Use
	Missing, Dynamic []Use
}

func New(c *locales.Prepared) *Index { return &Index{Catalog: c, ByID: map[string][]Use{}} }
func (i *Index) Add(u Use) {
	if u.Key == "" {
		return
	}
	if j, ok := i.Catalog.Keys[u.Key]; ok {
		id := i.Catalog.Entries[j].ID
		i.ByID[id] = append(i.ByID[id], u)
	} else {
		i.Missing = append(i.Missing, u)
	}
}
func (i *Index) Unused(e *locales.Entry) bool {
	if len(i.ByID[e.ID]) > 0 {
		return false
	}
	for _, key := range append([]string{e.Key()}, e.Aliases...) {
		for _, prefix := range i.Catalog.Dynamic {
			if strings.HasPrefix(key, prefix) {
				return false
			}
		}
	}
	return true
}
func (i *Index) Screen(path string, d *uidoc.Document) {
	for _, e := range d.Elements {
		add := func(field, key string) {
			if key == "" {
				return
			}
			if d.Domain != "" && !strings.Contains(key, ".") && len(key) != 32 {
				key = d.Domain + "." + key
			}
			i.Add(Use{Path: path, Element: e.ID.String(), Field: field, Key: key})
		}
		for _, b := range e.Bindings {
			if b.Source == "locale" {
				add(b.Target, b.Path)
			}
		}
		add("accessibleKey", e.Control.NameKey)
		add("tooltipKey", e.Control.TooltipKey)
		add("placeholderKey", e.Control.PlaceholderKey)
	}
}

func (i *Index) Script(path string, src []byte) error {
	if len(src) > locales.MaxSource {
		return fmt.Errorf("%s too large", path)
	}
	var sc scanner.Scanner
	sc.Init(bytes.NewReader(src))
	var issue error
	sc.Error = func(s *scanner.Scanner, msg string) { issue = fmt.Errorf("%s:%d: %s", path, s.Line, msg) }
	names := []string{"Translate", "CountText", "NamedText", "DecimalText", "FormatText", "TypeLine"}
	for k := sc.Scan(); k != scanner.EOF; k = sc.Scan() {
		if k != scanner.Ident || !slices.Contains(names, sc.TokenText()) {
			continue
		}
		u := Use{Path: path, Line: sc.Line, Field: sc.TokenText()}
		if sc.Scan() != '(' {
			continue
		}
		k = sc.Scan()
		if k == scanner.String || k == scanner.RawString {
			key, err := strconv.Unquote(sc.TokenText())
			if next := sc.Scan(); err == nil && (next == ',' || next == ')') {
				u.Key = key
				i.Add(u)
				continue
			}
		}
		i.Dynamic = append(i.Dynamic, u)
	}
	return issue
}
