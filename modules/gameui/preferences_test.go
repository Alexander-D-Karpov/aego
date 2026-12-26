package gameui

import (
	"os"
	"strings"
	"testing"

	nav "go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
)

func profileHost(t *testing.T) (*Host, *screen) {
	data, err := os.ReadFile("authoring/templates/profile.aeui")
	if err != nil {
		t.Fatal(err)
	}
	h, _, _ := controls(t, string(data))
	h.settings = settings.New()
	for _, d := range []settings.Desc{
		{Owner: "audio", ID: "audio.sound", Kind: schema.KindBool, Category: "Audio", Doc: "Allow station playback", Flags: settings.User},
		{Owner: "extra", ID: "extra.density", Kind: schema.KindFloat64, Category: "Graphics", Min: 0, Max: 1, HasMin: true, HasMax: true, Flags: settings.User},
		{Owner: "extra", ID: "extra.test", Kind: schema.KindString, Category: "Graphics", Flags: settings.User, EnabledWhen: func(*settings.Store) bool { return false }},
	} {
		if _, err := h.settings.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	h.settings.Start()
	h.BeginInput(nav.Surface{Width: 854, Height: 580, Density: 1})
	if !h.OpenPreferences() {
		t.Fatal("profile not opened")
	}
	first := h.preferences
	if !h.OpenPreferences() || h.preferences != first {
		t.Fatal("reopening replaced the profile draft")
	}
	s, _ := h.resolve(h.preferences.dialog)
	if len(s.modals) != 1 {
		t.Fatal("duplicate system menu")
	}
	return h, s
}
func TestEditablePreferences(t *testing.T) {
	h, s := profileHost(t)
	p := h.preferences
	use := func(name string) {
		t.Helper()
		h.layout(854, 580)
		i := p.fields[name]
		if !s.eligible(i, false) {
			t.Fatal(name, s.boxes[i], s.state[i].bound)
		}
		h.activate(s.at(p.dialog.slot, i), p.player)
	}
	field := func(name string) *widget { return &s.state[p.fields[name]] }
	field("toggle").checked = true
	use("toggle")
	field("search").committed = "density"
	use("search")
	if p.key != 2 || len(field("list").options) != 1 {
		t.Fatal(p.key)
	}
	field("range").value = .5
	use("range")
	if h.settings.Bool(1) || h.settings.Float(2) != 0 {
		t.Fatal("draft leaked")
	}
	use("apply")
	if !h.settings.Bool(1) || h.settings.Float(2) != .5 {
		t.Fatal(p.note)
	}
	field("search").committed = "playback"
	use("search")
	if p.key != 1 {
		t.Fatal("help search")
	}
	use("reset")
	use("apply")
	if !h.settings.Bool(1) {
		t.Fatal("reset without confirmation")
	}
	use("reset")
	use("reset")
	use("apply")
	if h.settings.Bool(1) {
		t.Fatal("reset ignored")
	}
	field("search").committed = "extra.test"
	use("search")
	if field("value").bound.collapsed == false || !strings.Contains(field("detail").bound.text, "Unavailable") {
		t.Fatal(field("detail").bound.text)
	}
	field("search").committed = "not-a-setting"
	use("search")
	if p.key != 0 {
		t.Fatal("unexpected match")
	}
	use("close")
	if h.PreferencesOpen() || len(h.pending) != 0 {
		t.Fatal("profile actions leaked into game")
	}
}
func TestReachablePreferences(t *testing.T) {
	h, s := profileHost(t)
	p := h.preferences
	for _, k := range []float32{1, 1.5, 2} {
		h.SetReadability(k, 0)
		h.BeginInput(nav.Surface{Width: 854, Height: 580, Density: 1})
		h.inputs[p.player].focus = target{}
		seen := map[string]bool{}
		for range 48 {
			f := h.next(p.player, h.inputs[p.player].focus, 1)
			if f.slot.IsZero() {
				break
			}
			h.inputs[p.player].focus = f
			b := s.boxes[f.index]
			if b.Clip.W < 44 || b.Clip.H < 43.99 {
				t.Fatalf("text %g %v %+v", k, s.template.Items[f.index].Element.Action, b)
			}
			seen[s.template.Items[f.index].Element.Action] = true
		}
		for _, action := range []string{"pref.list", "pref.search", "pref.apply", "pref.close", "pref.toggle", "pref.section"} {
			if !seen[action] {
				t.Fatalf("text %g missing %s in %v", k, action, seen)
			}
		}
	}
}
