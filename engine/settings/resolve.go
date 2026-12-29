package settings

import (
	"fmt"

	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
)

// Resolution contains only project defaults. Player and session values stay in the live store.
type Resolution struct {
	Values      map[Key]schema.Value
	Origins     map[Key]string
	Unavailable []string
}

func (s *Store) DecodeOverride(k Key, v aetext.Value) (schema.Value, error) {
	e := s.at(k)
	if e == nil || !e.d.Flags.Has(Project) || e.d.Flags.Has(Transient) || s.ProjectLocked(k) {
		return schema.Value{}, bad("override", "requires an editable project setting")
	}
	if e.d.Kind == schema.KindInt64 && v.Kind != aetext.VInt {
		return schema.Value{}, bad(e.d.ID, "expects an integer")
	}
	value, err := s.decode(e, v)
	if err != nil {
		return schema.Value{}, bad(e.d.ID, err.Error())
	}
	return s.check(e, value)
}

func (s *Store) EncodeOverride(k Key, v schema.Value) (aetext.Value, error) {
	value, err := s.Check(k, v)
	if err != nil {
		return aetext.Value{}, err
	}
	encoded := s.encode(s.at(k), value)
	if _, err = s.DecodeOverride(k, encoded); err != nil {
		return aetext.Value{}, err
	}
	return encoded, nil
}

func (s *Store) resolveBlock(result *Resolution, block *aetext.Node, accept func(Key) bool) error {
	if block == nil {
		return nil
	}
	for _, f := range block.Fields {
		k := s.Key(f.Name)
		if accept != nil && !accept(k) {
			continue
		}
		if s.Desc(k) == nil || s.ProjectLocked(k) {
			result.Unavailable = append(result.Unavailable, f.Name)
			continue
		}
		value, err := s.DecodeOverride(k, f.Value)
		if err != nil {
			return fmt.Errorf("%s: %w", block.Label, err)
		}
		result.Values[k], result.Origins[k] = value, block.Label
	}
	return nil
}

// Resolve expands an explicitly selected quality once, before point overrides from the named build.
func (s *Store) Resolve(base map[Key]schema.Value, platform, build *aetext.Node) (Resolution, error) {
	r := Resolution{Values: make(map[Key]schema.Value, len(base)), Origins: make(map[Key]string)}
	for k, v := range base {
		if d := s.Desc(k); d == nil || !d.Flags.Has(Project) || s.ProjectLocked(k) {
			return Resolution{}, bad("defaults", "unknown or read-only setting")
		}
		r.Values[k], r.Origins[k] = clone(v), "project"
	}
	if err := s.resolveBlock(&r, platform, nil); err != nil {
		return Resolution{}, err
	}
	if err := s.resolveBlock(&r, build, func(k Key) bool { return k != 0 && k == s.preset }); err != nil {
		return Resolution{}, err
	}
	if value, ok := r.Values[s.preset]; ok {
		c, ok := s.choiceOf(s.at(s.preset), value)
		if !ok {
			return Resolution{}, bad("quality", "unknown preset")
		}
		if c.Name != PresetCustom {
			for i := range s.list {
				k := Key(i + 1)
				e := &s.list[i]
				v, yes := e.d.Presets[c.Name]
				if !yes || !e.d.Flags.Has(Project) {
					continue
				}
				if s.ProjectLocked(k) {
					return Resolution{}, bad(e.d.ID, "incompatible owner version for quality preset")
				}
				n, err := s.check(e, v)
				if err != nil {
					return Resolution{}, err
				}
				r.Values[k], r.Origins[k] = n, c.Name
			}
		}
	}
	if err := s.resolveBlock(&r, build, func(k Key) bool { return k == 0 || k != s.preset }); err != nil {
		return Resolution{}, err
	}
	return r, nil
}

// ProjectSource reads a detached base layer for editing even while the runtime uses target defaults.
func (s *Store) ProjectSource(n *aetext.Node) map[Key]schema.Value {
	if n == nil {
		return map[Key]schema.Value{}
	}
	temp := *s
	temp.diags = nil
	temp.owners = make(map[string]*owner, len(s.owners))
	for name, o := range s.owners {
		v := *o
		temp.owners[name] = &v
	}
	base, _ := temp.read(n, false, "project")
	return base
}

func (s *Store) QualityKey() Key { return s.preset }

func (s *Store) CustomQuality() (schema.Value, bool) {
	if d := s.Desc(s.preset); d != nil {
		for _, c := range d.Choices {
			if c.Name == PresetCustom {
				return c.Value, true
			}
		}
	}
	return schema.Value{}, false
}
