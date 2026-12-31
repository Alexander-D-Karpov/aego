package settings

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
)

func TestDescriptorConflicts(t *testing.T) {
	st := New()
	v := OwnerVersion{Owner: "mixer", Version: 2}
	if st.OwnerVersion(v) != nil || st.OwnerVersion(v) == nil {
		t.Fatal("duplicate version")
	}
	d := volume("mixer")
	d.Choices = []Choice{{Name: "off", Value: schema.Bool(false)}}
	if _, err := st.Register(d); err == nil {
		t.Fatal("choice type")
	}
	d.Choices = nil
	d.Presets = map[string]schema.Value{"High": schema.String("invalid")}
	if _, err := st.Register(d); err == nil {
		t.Fatal("preset type")
	}
	d.Presets = nil
	d.DependsOn = []string{"fx.music"}
	reg(t, st, d)
	if st.ValidateDependencies() == nil {
		t.Fatal("missing dependency")
	}
	b := volume("fx")
	b.DependsOn = []string{d.ID}
	reg(t, st, b)
	if err := st.ValidateDependencies(); err == nil || !strings.Contains(err.Error(), "mixer.music -> fx.music -> mixer.music") {
		t.Fatal(err)
	}
	d.DependsOn[0] = "changed"
	if st.Desc(st.Key(d.ID)).DependsOn[0] != "fx.music" {
		t.Fatal("descriptor alias")
	}
}

func TestUnavailableOverride(t *testing.T) {
	b := &aetext.Node{Head: "settingOverrides", Label: "web"}
	b.SetField("fx.music", aetext.Float64(.8))
	original := string(aetext.Write(b))
	st := New()
	r, err := st.Resolve(nil, b, nil)
	if err != nil || len(r.Unavailable) != 1 || r.Unavailable[0] != "fx.music" || string(aetext.Write(b)) != original {
		t.Fatal(r, err)
	}
	k := reg(t, st, volume("fx"))
	r, err = st.Resolve(nil, b, nil)
	if err != nil || len(r.Unavailable) > 0 || r.Values[k].F != .8 {
		t.Fatal(r, err)
	}
}

func TestPresetValidatesWholeChange(t *testing.T) {
	st := New()
	preset := reg(t, st, Desc{ID: "gfx.quality", Owner: "gfx", Kind: schema.KindEnum, Flags: User, Preset: true, Choices: []Choice{{Name: PresetCustom, Value: schema.Enum(0)}, {Name: "Low", Value: schema.Enum(1)}}})
	a := volume("fx")
	a.Flags |= Confirm
	a.Presets = map[string]schema.Value{"Low": schema.Float64(.1)}
	k := reg(t, st, a)
	b := volume("mix")
	b.Presets = a.Presets
	supported := false
	b.Supports = func(schema.Value) bool { return supported }
	reg(t, st, b)
	st.Freeze()
	apply := func() error {
		tx := st.Begin()
		if err := tx.Set(preset, schema.Enum(1)); err != nil {
			t.Fatal(err)
		}
		return tx.ApplyProfile()
	}
	if apply() == nil || st.Int(preset) != 0 || st.Float(k) != 1 || st.Dirty() {
		t.Fatal("partial apply")
	}
	supported = true
	if err := apply(); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Pending(); !ok || st.Float(k) != .1 {
		t.Fatal("preset skipped trial")
	}
	st.Tick(DefaultConfirm + 1)
	if st.Int(preset) != 0 || st.Float(k) != 1 {
		t.Fatal("partial rollback")
	}
}
