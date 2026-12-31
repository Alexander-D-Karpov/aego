package locales

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/ids"
)

// Rename keeps the previous symbol as an alias, so scripts, dynamic keys and old saves stay valid.
func (t *Table) Rename(index int, name string) error {
	if index < 0 || index >= len(t.Entries) || !symbol(name) {
		return fmt.Errorf("invalid key or selection")
	}
	e := &t.Entries[index]
	if name == e.Name {
		return nil
	}
	next := *e
	next.Name = name
	for i, other := range t.Entries {
		if i != index && (other.Key() == next.Key() || slices.Contains(other.Aliases, next.Key())) {
			return fmt.Errorf("duplicate key %s", next.Key())
		}
	}
	next.Aliases = slices.DeleteFunc(slices.Clone(e.Aliases), func(s string) bool { return s == next.Key() })
	next.Aliases = append(next.Aliases, e.Key())
	*e = next
	return nil
}

func (t *Table) Add(domain, name, context, source string) error {
	e := Entry{ID: ids.NewNodeID().String(), Name: name, Domain: domain, Context: context, Translations: map[string]Translation{
		t.Default: {State: Ready, Revision: 1, Source: 1, Forms: map[string]string{Other: source}},
	}}
	t.Entries = append(t.Entries, e)
	if _, err := Prepare(t); err != nil {
		t.Entries = t.Entries[:len(t.Entries)-1]
		return err
	}
	return nil
}

func (t *Table) Set(index int, tag, form, text, state string) error {
	if index < 0 || index >= len(t.Entries) {
		return fmt.Errorf("no such entry")
	}
	e := &t.Entries[index]
	tr, found := e.Translations[tag]
	if tag == t.Default {
		state = Ready
	}
	source := e.Translations[t.Default].Revision
	if old, ok := tr.Forms[form]; ok && old == text && tr.State == state && tr.Source == source {
		return nil
	}
	tr.Forms = maps.Clone(tr.Forms)
	if !found {
		tr.Forms = map[string]string{}
	}
	tr.Forms[form] = text
	tr.State = state
	tr.Revision++
	tr.Source = source
	if tag == t.Default {
		tr.Source = tr.Revision
	}
	e.Translations[tag] = tr
	return nil
}
func (t *Table) AddLanguage(raw string) error {
	tag, err := Canonical(raw)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(t.Languages, func(l Language) bool { return l.Tag == tag }) {
		return fmt.Errorf("duplicate language %s", tag)
	}
	t.Languages = append(t.Languages, Language{Tag: tag})
	return nil
}

func (t *Table) Matches(i int, query string) bool {
	e := &t.Entries[i]
	if query == "" {
		return true
	}
	query = strings.ToLower(query)
	if strings.Contains(strings.ToLower(e.Key()+" "+e.Note), query) {
		return true
	}
	for _, tr := range e.Translations {
		for _, s := range tr.Forms {
			if strings.Contains(strings.ToLower(s), query) {
				return true
			}
		}
	}
	return false
}
