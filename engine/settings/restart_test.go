package settings

import (
	"bytes"
	"errors"
	"testing"

	"go.akarpov.ru/aego/engine/schema"
)

func TestRestartSettingKeepsActiveOwner(t *testing.T) {
	var persisted []byte
	applied, notifications := 0, 0
	open := func() (*Store, Key) {
		s := New()
		k := reg(t, s, Desc{ID: "video.device", Owner: "video", Kind: schema.KindInt64, Default: schema.Int64(1),
			Flags: User | Project | Restart, Apply: func(v schema.Value) error { applied++; return nil }})
		s.Freeze()
		if err := s.LoadProfile(persisted, "preferences"); err != nil {
			t.Fatal(err)
		}
		s.SetPersist(func(data []byte) error { persisted = bytes.Clone(data); return nil })
		s.Start()
		s.Subscribe(k, func(Key) { notifications++ })
		return s, k
	}
	s, k := open()
	set := func(n int64) {
		d := s.Edit()
		if err := d.Set(k, schema.Int64(n)); err != nil {
			t.Fatal(err)
		}
		if err := d.Apply(); err != nil {
			t.Fatal(err)
		}
	}
	set(2)
	for lang, want := range map[string]string{"en": "Current 1 · After restart 2", "ru": "Сейчас 1 · После перезапуска 2"} {
		if got := s.RestartHint(k, lang); got != want {
			t.Errorf("%s: want %q, got %q", lang, want, got)
		}
	}
	if !s.NeedsRestart() || s.Int(k) != 1 || s.Source(k) != LayerDefault || applied != 1 || notifications != 0 || s.Edit().Value(k).I != 2 {
		t.Fatal("pending value reached active owner", s.Int(k), s.Source(k), applied, notifications)
	}
	set(1)
	if s.NeedsRestart() {
		t.Fatal("restored value still requires restart")
	}
	set(3)
	s, k = open()
	if s.NeedsRestart() || s.Int(k) != 3 || s.Source(k) != LayerUser || applied != 2 || notifications != 0 {
		t.Fatal("restart did not apply the saved value", s.Int(k), applied, notifications)
	}
	s.SetPersist(func([]byte) error { return errors.New("write failed") })
	d := s.Edit()
	if d.Set(k, schema.Int64(4)) != nil || d.Apply() == nil || s.NeedsRestart() || s.Edit().Value(k).I != 3 || s.Int(k) != 3 || applied != 2 {
		t.Fatal("failed save changed active or scheduled value")
	}
}
