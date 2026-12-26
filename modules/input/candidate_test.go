package input

import (
	"testing"

	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	raw "go.akarpov.ru/aego/platform/input"
)

func TestCaptureSeatAndNoise(t *testing.T) {
	cfg := Default()
	cfg.Players = 2
	cfg.Actions = append(cfg.Actions, act("Aim", Axis2D, "Pad.RightStick"))
	s := NewService(cfg, UserKeys{})
	var in raw.State
	in.ApplyPadAdded(77, "left")
	in.ApplyPadAdded(33, "right")
	s.Assign(0, 1)
	s.Assign(1, 2)
	in.ApplyPadButton(33, raw.PadA, true)
	c, e := s.BeginCapture(1, "Jump", "single", &in)
	if e != nil {
		t.Fatal(e)
	}
	poll := func(want string) {
		t.Helper()
		x, err := c.Poll(&in, .01)
		if err != nil || x != want {
			t.Fatalf("got %q want %q err %v", x, want, err)
		}
		in.BeginFrame()
	}
	poll("")
	in.ApplyPadButton(33, raw.PadA, false)
	in.ApplyPadButton(77, raw.PadX, true)
	in.ApplyKeyDown(raw.KeyB, 0, 0, false)
	in.ApplyPadAxis(33, raw.PadLeftX, .1)
	poll("")
	in.ApplyPadButton(33, raw.PadY, true)
	poll("Pad.Y")
	if s.action(1, s.acts["Jump"]).Bindings[1].String() != "Pad.A" {
		t.Fatal("captured into active mapping")
	}
	in.ApplyPadButton(33, raw.PadY, false)
	for _, trial := range []struct {
		name, mode string
		buttons    []raw.PadButton
		want       string
	}{
		{"Jump", "chord", []raw.PadButton{raw.PadX, raw.PadB}, "Pad.X+Pad.B"},
		{"Move", "directions", []raw.PadButton{raw.PadLeft, raw.PadRight}, "Pad.DPadLeft/Pad.DPadRight"},
		{"Aim", "directions", []raw.PadButton{raw.PadLeft, raw.PadRight, raw.PadDown, raw.PadUp}, "Pad.DPadLeft/Pad.DPadRight/Pad.DPadDown/Pad.DPadUp"},
	} {
		c, e = s.BeginCapture(1, trial.name, trial.mode, &in)
		if e != nil {
			t.Fatal(e)
		}
		for i, b := range trial.buttons {
			poll("")
			in.ApplyPadButton(33, b, true)
			if i == len(trial.buttons)-1 {
				poll(trial.want)
			} else {
				poll("")
			}
			in.ApplyPadButton(33, b, false)
		}
	}
	c, _ = s.BeginCapture(1, "Aim", "single", &in)
	poll("")
	in.ApplyPadAxis(33, raw.PadRightY, -.9)
	poll("Pad.RightStick")
	in.ApplyPadAxis(33, raw.PadRightY, 0)
	c, _ = s.BeginCapture(1, "Move", "single", &in)
	poll("")
	in.ApplyPadAxis(33, raw.PadRightX, .9)
	poll("Pad.RightX")
	c, _ = s.BeginCapture(1, "Move", "single", &in)
	if _, err := c.Poll(&in, 16); err == nil {
		t.Fatal("capture did not expire")
	}
	c, _ = s.BeginCapture(1, "Move", "single", &in)
	in.ApplyPadRemoved(33)
	if _, err := c.Poll(&in, .1); err == nil {
		t.Fatal("disconnected capture")
	}
}
func TestConflictPlanAndSeatProfile(t *testing.T) {
	cfg := Config{Players: 2, Actions: []Action{act("Jump", Button, "Pad.A"), act("Dash", Button, "Pad.X"), act("Back", Button, "Pad.B"), act("Look", Axis1D, "Pad.LeftX"), act("Edit", Button, "Pad.Y")}, Contexts: []Context{{Name: "game", Actions: []string{"Jump", "Dash", "Back", "Look"}}, {Name: "edit", Actions: []string{"Edit"}}}, Stack: []string{"game"}}
	profile := settings.New()
	keys := UserKeys{Store: profile, Bind: map[string]settings.Key{}}
	keys.seats[1] = map[string]settings.Key{}
	for _, a := range cfg.Actions {
		for p := range 2 {
			k, e := profile.Register(settings.Desc{ID: seatID(p, a.Name), Owner: ID, Kind: schema.KindList, Default: bindingList(a.Bindings), Validate: validateBindings(a.Kind), Flags: settings.User | settings.Controls})
			if e != nil {
				t.Fatal(e)
			}
			if p == 0 {
				keys.Bind[a.Name] = k
			} else {
				keys.seats[p][a.Name] = k
			}
		}
	}
	profile.Start()
	s := NewService(cfg, keys)
	defer s.Close()
	d := profile.Edit()
	get := func(id string) []string {
		var out []string
		for _, x := range d.Value(profile.Key(id)).List {
			out = append(out, x.S)
		}
		return out
	}
	if _, err := s.Plan(1, "Jump", 0, "Pad.B", get); err != nil {
		t.Fatal(err)
	}
	pl, _ := s.Plan(1, "Jump", 0, "Pad.B", get)
	if pl.Replace != nil || len(pl.Swap) != 2 {
		t.Fatal("Back must survive", pl)
	}
	pl, _ = s.Plan(1, "Jump", 0, "Pad.LeftX", get)
	if len(pl.Swap) != 0 || len(pl.Replace) != 2 {
		t.Fatal("cross-type swap", pl)
	}
	pl, _ = s.Plan(1, "Jump", 0, "Pad.Y", get)
	if len(pl.Conflicts) != 0 {
		t.Fatal("exclusive contexts")
	}
	s.SetContexts("game", "edit")
	pl, _ = s.Plan(1, "Jump", 0, "Pad.Y", get)
	if len(pl.Conflicts) != 1 {
		t.Fatal("stacked contexts")
	}
	pl, _ = s.Plan(1, "Jump", 0, "Pad.X", get)
	if len(pl.Swap) != 2 {
		t.Fatal(pl)
	}
	for _, ed := range pl.Swap {
		if err := d.Set(profile.Key(ed.Setting), settings.Strings(ed.Slots...)); err != nil {
			t.Fatal(err)
		}
	}
	if s.GlyphP(1, "Jump") != "[A]" {
		t.Fatal("preview leaked")
	}
	if err := d.Apply(); err != nil {
		t.Fatal(err)
	}
	s.Assign(1, 2)
	s.Assign(1, 1)
	if s.GlyphP(1, "Jump") != "[X]" || s.GlyphP(1, "Dash") != "[A]" || s.GlyphP(0, "Jump") != "[A]" {
		t.Fatal("seat mapping or glyph stale")
	}
}

func TestPadCancelAndQuickTap(t *testing.T) {
	s := NewService(Default(), UserKeys{})
	defer s.Close()
	var in raw.State
	in.ApplyPadAdded(55, "gamepad")
	s.Assign(0, 1)
	for _, button := range []raw.PadButton{raw.PadBack, raw.PadX} {
		in.BeginFrame()
		c, e := s.BeginCapture(0, "Jump", "single", &in)
		if e != nil {
			t.Fatal(e)
		}
		c.Poll(&in, .01)
		in.ApplyPadButton(55, button, true)
		in.ApplyPadButton(55, button, false)
		got, err := c.Poll(&in, .01)
		if button == raw.PadBack && err == nil || button == raw.PadX && (err != nil || got != "Pad.X") {
			t.Fatal(button, got, err)
		}
	}
}
