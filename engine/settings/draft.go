package settings

import (
	"slices"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
)

// Draft retains the editing base independently of changes by scripts and other screens.
type Draft struct {
	store    *Store
	revision uint64
	initial  []schema.Value
	edits    map[Key]change
	invalid  map[Key]error
	input    map[Key]string
}

func (s *Store) Edit() *Draft {
	d := &Draft{store: s, edits: make(map[Key]change), invalid: make(map[Key]error), input: make(map[Key]string)}
	d.Revert()
	return d
}
func (d *Draft) Revert() {
	clear(d.edits)
	clear(d.invalid)
	clear(d.input)
	d.revision = d.store.revision
	d.initial = slices.Grow(d.initial[:0], d.store.Len())
	d.store.Each(func(k Key, _ *Desc) {
		v, _ := d.store.at(k).value()
		d.initial = append(d.initial, clone(v))
	})
}
func (d *Draft) Dirty() bool { return len(d.edits)+len(d.invalid) > 0 }
func (d *Draft) Stale() bool { return d.revision != d.store.revision }
func (d *Draft) Value(k Key) schema.Value {
	if c, ok := d.edits[k]; ok {
		return clone(c.v)
	}
	if k == 0 || int(k) > len(d.initial) {
		return schema.Value{}
	}
	return clone(d.initial[k-1])
}
func (d *Draft) EditText(k Key) string {
	if text, ok := d.input[k]; ok {
		return text
	}
	return d.store.EditText(k, d.Value(k))
}
func (d *Draft) SetText(k Key, text string) error {
	v, err := d.store.ParseEntry(k, text)
	if err == nil {
		return d.Set(k, v)
	}
	if len(text) <= 64<<10 {
		d.input[k] = text
	}
	d.invalid[k] = err
	return err
}
func (d *Draft) Set(k Key, v schema.Value) error {
	if int(k) > len(d.initial) {
		return bad("profile", "unregistered setting in this draft")
	}
	t := d.store.Begin()
	if err := t.Set(k, v); err != nil {
		d.invalid[k] = err
		return err
	}
	delete(d.invalid, k)
	delete(d.input, k)
	if Equal(d.initial[k-1], t.list[0].v) {
		delete(d.edits, k)
	} else {
		d.edits[k] = t.list[0]
	}
	return nil
}
func (d *Draft) Reset(k Key) {
	delete(d.invalid, k)
	delete(d.input, k)
	s := d.store
	if e := s.at(k); e != nil && e.d.Flags.Has(User) && s.owners[e.d.Owner].newer == nil {
		if !e.hasUser {
			delete(d.edits, k)
			return
		}
		d.edits[k] = change{k: k, v: clone(s.Base(k)), reset: true}
	}
}
func (d *Draft) Apply() error {
	if len(d.invalid) > 0 {
		var first Key = ^Key(0)
		for k := range d.invalid {
			first = min(first, k)
		}
		return d.invalid[first]
	}
	tx := d.store.Begin()
	tx.revision = d.revision
	// Registration order keeps device apply and notification order reproducible.
	for k := Key(1); int(k) <= d.store.Len(); k++ {
		if c, ok := d.edits[k]; ok {
			if c.reset {
				tx.Reset(k)
			} else if err := tx.Set(k, c.v); err != nil {
				return err
			}
		}
	}
	if err := tx.ApplyProfile(); err != nil {
		return err
	}
	d.Revert()
	return nil
}

func (s *Store) DisabledReason(k Key, lang string) string {
	d := s.Desc(k)
	if d == nil {
		return i18n.T("editor.projectsettings.profile_unregistered", "The module is unavailable.").In(lang)
	}
	if s.readOnly || s.owners[d.Owner].newer != nil {
		return i18n.T("editor.projectsettings.profile_newer", "This profile needs a newer version.").In(lang)
	}
	if s.Source(k) == LayerSession {
		return i18n.T("editor.projectsettings.profile_override", "A session override is active.").In(lang)
	}
	if !s.Enabled(k) {
		if d.Doc != "" {
			return d.HelpIn(lang)
		}
		return i18n.T("editor.projectsettings.profile_unsupported", "Unavailable on this device or in the current mode.").In(lang)
	}
	return ""
}
