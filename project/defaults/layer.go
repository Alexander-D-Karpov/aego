// Package defaults applies the same rules to authoring, automation and packaged settings.
package defaults

import (
	"fmt"
	"maps"

	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
)

type Layer struct {
	Store   *settings.Store
	Project *project.Project
	Base    map[settings.Key]schema.Value
	ID      string
}

func (l Layer) IsBuild() bool { return l.ID != "" && l.ID != "desktop" && l.ID != "web" }

func (l Layer) Resolve() (settings.Resolution, error) {
	return l.Without(0, 0)
}

func (l Layer) Without(reset, paired settings.Key) (settings.Resolution, error) {
	var platform, build *aetext.Node
	if l.IsBuild() {
		b, ok := l.Project.BuildPreset(l.ID)
		if !ok || b.ID != l.ID {
			return settings.Resolution{}, fmt.Errorf("unknown build ID %q", l.ID)
		}
		target := "desktop"
		if b.Target == "web" {
			target = "web"
		}
		platform = l.Project.OverrideBlock(target)
		build = l.Project.OverrideBlock(l.ID)
	} else if l.ID != "" {
		platform = l.Project.OverrideBlock(l.ID)
	}
	values := l.Base
	if reset != 0 {
		if l.ID == "" {
			values = maps.Clone(values)
			delete(values, reset)
			delete(values, paired)
		} else {
			block := &platform
			if l.IsBuild() {
				block = &build
			}
			if *block != nil {
				*block = (*block).Clone()
				for _, k := range []settings.Key{reset, paired} {
					if d := l.Store.Desc(k); d != nil {
						(*block).RemoveField(d.ID)
					}
				}
			}
		}
	}
	return l.Store.Resolve(values, platform, build)
}

func (l Layer) Explicit(k settings.Key) (aetext.Value, bool) {
	if l.ID == "" {
		if val, ok := l.Base[k]; ok {
			encoded, err := l.Store.EncodeOverride(k, val)
			return encoded, err == nil
		}
	} else if b := l.Project.OverrideBlock(l.ID); b != nil {
		if d := l.Store.Desc(k); d != nil {
			return b.Field(d.ID)
		}
	}
	return aetext.Value{}, false
}

func (l Layer) Inherit(k settings.Key) {
	if l.ID == "" {
		delete(l.Base, k)
	} else if d := l.Store.Desc(k); d != nil {
		l.Project.Inherit(l.ID, d.ID)
	}
}

// Put materializes siblings from the selected quality before switching to Custom.
func (l Layer) Put(k settings.Key, v schema.Value) error {
	s := l.Store
	d := s.Desc(k)
	if d == nil {
		return fmt.Errorf("unknown setting")
	}
	if l.IsBuild() && d.Preset {
		return fmt.Errorf("choose quality on a platform or the project")
	}
	type edit struct {
		key     settings.Key
		value   schema.Value
		encoded aetext.Value
	}
	var edits []edit
	queue := func(key settings.Key, val schema.Value) error {
		enc, err := s.EncodeOverride(key, val)
		if err != nil {
			return err
		}
		normalized, err := s.DecodeOverride(key, enc)
		if err != nil {
			return err
		}
		edits = append(edits, edit{key, normalized, enc})
		return nil
	}
	if err := queue(k, v); err != nil {
		return err
	}
	if !l.IsBuild() && len(d.Presets) > 0 {
		if custom, ok := s.CustomQuality(); ok {
			resolved, err := l.Resolve()
			if err != nil {
				return err
			}
			quality := s.QualityKey()
			if active, has := resolved.Values[quality]; has && !settings.Equal(active, custom) {
				for other := settings.Key(1); int(other) <= s.Len(); other++ {
					if other == k {
						continue
					}
					if _, member := s.Desc(other).Presets[resolved.Origins[other]]; member {
						if err := queue(other, resolved.Values[other]); err != nil {
							return err
						}
					}
				}
			}
			if err := queue(quality, custom); err != nil {
				return err
			}
		}
	}
	for _, e := range edits {
		if l.ID == "" {
			l.Base[e.key] = e.value
		} else {
			l.Project.Override(l.ID, s.Desc(e.key).ID, e.encoded)
		}
	}
	return nil
}
