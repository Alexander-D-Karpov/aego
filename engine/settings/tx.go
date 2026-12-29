package settings

import (
	"strconv"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/engine/schema"
)

type change struct {
	k     Key
	v     schema.Value
	reset bool
}

type Tx struct {
	s        *Store
	list     []change
	done     bool
	revision uint64
}

func (s *Store) Begin() *Tx {
	return &Tx{s: s, revision: s.revision}
}

func (t *Tx) find(k Key) int {
	for i := range t.list {
		if t.list[i].k == k {
			return i
		}
	}
	return -1
}

func (t *Tx) put(c change) {
	if i := t.find(c.k); i >= 0 {
		t.list[i] = c
		return
	}
	t.list = append(t.list, c)
}

func (t *Tx) Set(k Key, v schema.Value) error {
	e := t.s.at(k)
	switch {
	case e == nil:
		return bad("#"+strconv.Itoa(int(k)), "does not exist")
	case !e.d.Flags.Has(User):
		return bad(e.d.ID, "is not a player setting")
	}
	n, err := t.s.check(e, v)
	if err != nil {
		return err
	}
	t.put(change{k: k, v: n})
	return nil
}

func (t *Tx) SetID(id string, v schema.Value) error {
	k := t.s.Key(id)
	if k == 0 {
		return bad(id, "does not exist")
	}
	return t.Set(k, v)
}

func (t *Tx) Reset(k Key) {
	if t.s.at(k) != nil {
		t.put(change{k: k, reset: true})
	}
}

func (t *Tx) Value(k Key) (schema.Value, bool) {
	if i := t.find(k); i >= 0 && !t.list[i].reset {
		return t.list[i].v, true
	}
	return schema.Value{}, false
}

func (t *Tx) Len() int {
	return len(t.list)
}

func (t *Tx) Done() bool {
	return t.done
}

func (t *Tx) Revert() {
	t.list = nil
	t.done = true
}

func (t *Tx) Apply() error {
	return t.apply(0, false)
}

func (t *Tx) ApplyWithConfirm(seconds float64) error {
	return t.apply(seconds, false)
}

// ApplyProfile is the optimistic, durable path for a player editing a snapshot.
func (t *Tx) ApplyProfile() error {
	if t.s.revision != t.revision {
		return errs.New(errs.RevisionConflict, "The settings profile changed during editing. Revert and try again")
	}
	if t.s.readOnly {
		return bad("profile", "is read-only")
	}
	return t.apply(0, true)
}
func (t *Tx) apply(confirm float64, durable bool) error {
	s := t.s
	if t.done || len(t.list) == 0 {
		t.done = true
		return nil
	}
	if s.confirm != nil {
		return bad("profile", "is awaiting display confirmation")
	}
	t.done = true
	if err := t.expandPreset(); err != nil {
		return err
	}
	keys := make([]Key, 0, len(t.list)+1)
	for _, c := range t.list {
		d := s.Desc(c.k)
		if !d.Flags.Has(User) || s.owners[d.Owner].newer != nil {
			return bad(d.ID, "is read-only")
		}
		if durable && d.Flags.Has(Confirm) {
			confirm = DefaultConfirm
		}
		keys = append(keys, c.k)
	}
	if s.preset != 0 && t.find(s.preset) < 0 {
		keys = append(keys, s.preset)
	}
	snap := s.snapshot(keys)
	before := pending{started: s.now, duration: confirm, snap: snap, dirty: s.dirty, durable: durable}
	return s.publish(keys, func() {
		for _, c := range t.list {
			e := s.at(c.k)
			if c.reset {
				e.user, e.hasUser = schema.Value{}, false
			} else {
				e.user, e.hasUser = c.v, true
			}
		}
		s.matchPreset(t)
	}, func() error {
		if confirm > 0 {
			s.confirm = &before
		} else if durable && s.dirty {
			return s.Save()
		}
		return nil
	})
}

func (t *Tx) expandPreset() error {
	s := t.s
	i := t.find(s.preset)
	if s.preset == 0 || i < 0 || t.list[i].reset {
		return nil
	}
	c, ok := s.choiceOf(s.at(s.preset), t.list[i].v)
	if !ok || c.Name == PresetCustom {
		return nil
	}
	for j := range s.list {
		e := &s.list[j]
		k := Key(j + 1)
		pv, ok := e.d.Presets[c.Name]
		if !ok || t.find(k) >= 0 {
			continue
		}
		n, err := s.check(e, pv)
		if err != nil {
			return err
		}
		t.list = append(t.list, change{k: k, v: n})
	}
	return nil
}

func (s *Store) presetMatches(name string) bool {
	found := false
	for i := range s.list {
		e := &s.list[i]
		pv, ok := e.d.Presets[name]
		if !ok {
			continue
		}
		found = true
		n, _ := Normalize(e.d.Kind, pv)
		if v, _ := e.value(); !Equal(v, n) {
			return false
		}
	}
	return found
}

func (s *Store) matchPreset(t *Tx) {
	if s.preset == 0 || t.find(s.preset) >= 0 {
		return
	}
	touched := false
	for _, c := range t.list {
		if len(s.at(c.k).d.Presets) > 0 {
			touched = true
		}
	}
	if !touched {
		return
	}
	pe := s.at(s.preset)
	if !pe.d.Flags.Has(User) || s.owners[pe.d.Owner].newer != nil {
		return
	}
	pick := PresetCustom
	for _, c := range pe.d.Choices {
		if c.Name != PresetCustom && s.presetMatches(c.Name) {
			pick = c.Name
			break
		}
	}
	for _, c := range pe.d.Choices {
		if c.Name == pick {
			pe.user, pe.hasUser = c.Value, true
		}
	}
}
