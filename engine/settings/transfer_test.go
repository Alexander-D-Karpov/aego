package settings

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/engine/schema"
)

func TestPortablePlayerPreferences(t *testing.T) {
	makeStore := func() (*Store, Key, Key) {
		s := New()
		vol := volume("audio")
		vol.Flags |= Portable
		a := reg(t, s, vol)
		b := reg(t, s, Desc{ID: "game.captions", Owner: "game", Kind: schema.KindBool, Flags: User | Project | Portable})
		reg(t, s, Desc{ID: "game.output", Owner: "game", Kind: schema.KindString, Flags: User})
		reg(t, s, Desc{ID: "game.monitor", Owner: "game", Kind: schema.KindInt64, Flags: User | Confirm})
		s.Freeze()
		return s, a, b
	}
	s, a, b := makeStore()
	if err := s.LoadProfile([]byte("profile version=1 {\n game {\n output=\"/private/config\"\n monitor=4\n token=\"secret\"\n captions=false\n }\n audio {\n music=0.15\n }\n other {\n key=123\n }\n}\n"), "test"); err != nil {
		t.Fatal(err)
	}
	if err := s.Override(a, schema.Float64(.75)); err != nil {
		t.Fatal(err)
	}
	data, err := s.ExportPreferences()
	if err != nil {
		t.Fatal(err)
	}
	for _, excluded := range []string{"secret", "private", "monitor", "output", "other", "0.75"} {
		if bytes.Contains(data, []byte(excluded)) {
			t.Fatalf("export leaked %s", excluded)
		}
	}
	target, _, _ := makeStore()
	writes := 0
	var saved []byte
	target.SetPersist(func(data []byte) error { writes++; saved = data; return nil })
	draft, err := target.ImportPreferences(data)
	if err != nil || !draft.Changed(a) || !draft.Changed(b) || target.Dirty() || target.Float(a) != 1 || writes != 0 {
		t.Fatal("preview", err)
	}
	if err = draft.Apply(); err != nil || writes != 1 {
		t.Fatal("apply", err, writes)
	}
	fresh, _, _ := makeStore()
	existing, _, _ := makeStore()
	if err = existing.LoadProfile(saved, "existing"); err != nil {
		t.Fatal(err)
	}
	for _, player := range []*Store{fresh, existing} {
		if err = player.SetProject(map[Key]schema.Value{a: schema.Float64(.5), b: schema.Bool(true)}); err != nil {
			t.Fatal(err)
		}
	}
	if !fresh.Bool(b) || fresh.Float(a) != .5 || existing.Bool(b) || existing.Float(a) != .15 {
		t.Fatal("lost explicit false or existing profile")
	}
	if data2, err := existing.ExportPreferences(); err != nil || !bytes.Equal(data2, data) {
		t.Fatal("round trip", string(data2), err)
	}
	stale, err := fresh.ImportPreferences(data)
	if err != nil {
		t.Fatal(err)
	}
	if err = fresh.Override(a, schema.Float64(.8)); err != nil {
		t.Fatal(err)
	}
	if stale.Apply() == nil || fresh.Float(a) != .8 {
		t.Fatal("stale import")
	}
	for _, raw := range []string{"game.output=\"/private\"", "game.monitor=3", "other.key=1", "audio.music=0\n audio.music=1", "game.captions=1", "audio.music=1.9", "extra {}"} {
		if _, err = target.ImportPreferences([]byte("preferences version=1 {\n" + raw + "\n}\n")); err == nil {
			t.Fatal(raw)
		}
	}
	if _, err = target.ImportPreferences(make([]byte, MaxPreferences+1)); err == nil || writes != 1 {
		t.Fatal("unsafe import")
	}
}

func TestPreferenceSharingRequiresSafeType(t *testing.T) {
	for _, d := range []Desc{
		{Kind: schema.KindString, Flags: User | Portable}, {Kind: schema.KindList, Flags: User | Portable}, {Kind: schema.KindInt64, Flags: User | Portable | Confirm}, {Kind: schema.KindBool, Flags: Portable | Project},
	} {
		d.ID = "app.option"
		d.Owner = "app"
		if _, err := New().Register(d); err == nil {
			t.Fatal(d)
		}
	}
}
