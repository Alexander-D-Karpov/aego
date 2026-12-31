package settings

import (
	"errors"
	"math"
	"strings"
	"testing"

	"go.akarpov.ru/aego/engine/schema"
)

func TestProfileAtomicEditing(t *testing.T) {
	s := New()
	a := volume("sound")
	var applied float64
	a.Apply = func(v schema.Value) error { applied = v.F; return nil }
	k := reg(t, s, a)
	b := volume("chat")
	j := reg(t, s, b)
	s.Start()
	notified := 0
	s.Subscribe(0, func(Key) { notified++ })
	full := errors.New("storage quota exceeded")
	s.SetPersist(func([]byte) error { return full })
	d := s.Edit()
	old := s.Edit()
	if d.Set(j, schema.Float64(math.NaN())) == nil || d.Set(k, schema.Float64(.3)) != nil || d.Set(j, schema.Float64(.2)) != nil {
		t.Fatal("invalid validation")
	}
	if err := d.Apply(); !errors.Is(err, full) || s.Dirty() || s.Float(k) != 1 || s.Float(j) != 1 || applied != 1 || notified != 0 || !d.Dirty() || d.Stale() {
		t.Fatal(err, applied, notified, s.Diagnostics())
	}
	var saved []byte
	s.SetPersist(func(data []byte) error { saved = data; return nil })
	if err := d.Apply(); err != nil || s.Dirty() || len(saved) == 0 || applied != .3 || notified != 2 {
		t.Fatal(err)
	}
	if err := old.Set(k, schema.Float64(.4)); err != nil || old.Apply() == nil || s.Float(k) != .3 {
		t.Fatal("stale edit")
	}
	old.Revert()
	old.Reset(k)
	if err := old.Apply(); err != nil || s.Source(k) != LayerDefault || s.Float(j) != .2 {
		t.Fatal(err)
	}
}
func TestDisplayConfirmationNeverSavesTrial(t *testing.T) {
	s := New()
	a := volume("video")
	a.Flags |= Confirm
	k := reg(t, s, a)
	s.Start()
	saves := 0
	s.SetPersist(func([]byte) error { saves++; return errors.New("full") })
	d := s.Edit()
	for i := 0; i < 2; i++ {
		d.Revert()
		if d.Set(k, schema.Float64(.4)) != nil || d.Apply() != nil || s.Float(k) != .4 {
			t.Fatal("did not start trial")
		}
		if s.Save() != nil || saves != 0 {
			t.Fatal("trial leaked")
		}
		if i == 0 {
			s.Tick(14.99)
			if s.Float(k) != .4 {
				t.Fatal("early timeout")
			}
			s.Tick(15)
		} else if s.Keep() == nil || saves != 1 {
			t.Fatal("missing failure")
		}
		if s.Float(k) != 1 || s.Dirty() {
			t.Fatal("did not roll back")
		}
	}
}

func TestDraftRejectsIncompleteEdits(t *testing.T) {
	s := New()
	a, b := reg(t, s, volume("voice")), reg(t, s, volume("music"))
	s.Start()
	d := s.Edit()
	if d.Set(a, schema.Float64(.25)) != nil || d.SetText(b, "oops") == nil || d.EditText(b) != "oops" || d.Apply() == nil || s.Float(a) != 1 {
		t.Fatal("applied with malformed input")
	}
	if d.SetText(b, "0.6") != nil || d.Set(b, schema.Float64(math.NaN())) == nil || d.Apply() == nil || s.Float(a) != 1 {
		t.Fatal("applied with invalid value")
	}
	d.Reset(b)
	if d.Apply() != nil || s.Float(a) != .25 || s.Float(b) != 1 {
		t.Fatal("reset did not unblock draft")
	}
}
func TestSwitchProfileDoesNotMixLayers(t *testing.T) {
	s := New()
	a := reg(t, s, volume("audio"))
	lang := reg(t, s, Desc{ID: "settings.language", Owner: "settings", Kind: schema.KindString, Default: schema.String("en"), Flags: User})
	flash := reg(t, s, Desc{ID: "access.flash", Owner: "access", Kind: schema.KindBool, Default: schema.Bool(false), Flags: User})
	if err := s.SetProject(map[Key]schema.Value{a: schema.Float64(.75)}); err != nil {
		t.Fatal(err)
	}
	s.Start()
	var first, second []byte
	if err := s.SwitchProfile([]byte("profile version=1 {\n modded {\n future=9\n }\n}\n"), "one", func(b []byte) error { first = b; return nil }); err != nil {
		t.Fatal(err)
	}
	d := s.Edit()
	if d.Set(lang, schema.String("ru")) != nil || d.Set(flash, schema.Bool(true)) != nil || d.Set(a, schema.Float64(.2)) != nil || d.Apply() != nil || !strings.Contains(string(first), "future=9") {
		t.Fatal(string(first))
	}
	if err := s.SwitchProfile(nil, "two", func(b []byte) error { second = b; return nil }); err != nil {
		t.Fatal(err)
	}
	if !d.Stale() || s.Value(lang).S != "en" || s.Value(flash).I != 0 || s.Float(a) != .75 || s.Source(a) != LayerProject {
		t.Fatal("mixed layers")
	}
	d.Revert()
	if d.Set(a, schema.Float64(.5)) != nil || d.Apply() != nil || len(second) == 0 || strings.Contains(string(second), "future") {
		t.Fatal(string(second))
	}
	if s.SwitchProfile([]byte("broken {"), "bad", nil) == nil || s.Float(a) != .5 {
		t.Fatal("lost current profile on parse failure")
	}
	if err := s.SwitchProfile(first, "one", nil); err != nil || s.Float(a) != .2 || s.Value(lang).S != "ru" || s.Value(flash).I != 1 {
		t.Fatal(err, s.EncodeProfile())
	}
}

func TestConfirmationStartsAtFullDuration(t *testing.T) {
	for _, start := range []float64{1.001, 1.002, 1234567.89} {
		s := New()
		a := volume("video")
		a.Flags |= Confirm
		k := reg(t, s, a)
		s.Start()
		s.Tick(start)
		d := s.Edit()
		if err := d.Set(k, schema.Float64(.4)); err != nil {
			t.Fatal(err)
		}
		if err := d.Apply(); err != nil {
			t.Fatal(err)
		}
		if left, ok := s.Pending(); !ok || left != DefaultConfirm {
			t.Errorf("start %v: left %v, pending %v", start, left, ok)
		}
		end := start + DefaultConfirm
		s.Tick(math.Nextafter(end, start))
		if left, ok := s.Pending(); !ok || left <= 0 {
			t.Errorf("start %v: trial ended early, left %v", start, left)
		}
		s.Tick(end)
		if _, ok := s.Pending(); ok || s.Float(k) != 1 {
			t.Errorf("start %v: trial still active at deadline", start)
		}
	}
}
