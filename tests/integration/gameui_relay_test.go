package integration

import (
	"testing"
	"time"

	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/gameui"
	actions "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/platform"
	raw "go.akarpov.ru/aego/platform/input"
)

func TestGameUIRelay(t *testing.T) {
	s := startStation(t)
	a := actions.Of(s.world)
	s.tap(0x72)
	s.step()
	if !s.field("playing").Bool() {
		t.Fatal("no lobby")
	}
	s.key(raw.KeyEnter)
	s.key(raw.KeySpace)
	s.step(platform.Event{Kind: platform.EvPadAdded, Pad: raw.PadEvent{ID: 64, Name: "pad"}})
	s.pad(raw.PadStart)
	s.pad(raw.PadA)
	if a.Seat(0).Status != localplay.Ready || a.Seat(1).Status != localplay.Ready || a.Seat(1).Actor.IsZero() {
		t.Fatal(a.Seat(0), a.Seat(1))
	}
	for _, layout := range []string{"vertical", "horizontal", "shared"} {
		s.key(raw.KeyV)
		if a.Layout() != layout {
			t.Fatalf("wanted %s got %s", layout, a.Layout())
		}
	}
	axis := func(v float32) platform.Event {
		return platform.Event{Kind: platform.EvPadAxis, Pad: raw.PadEvent{ID: 64, Axis: raw.PadLeftX, Value: v}}
	}
	s.key(raw.KeyP)
	if s.world.Time.Paused() {
		t.Fatal("personal menu paused session")
	}
	s.step(axis(1))
	for range 9 {
		s.step()
	}
	if a.AxisP(1, "Thrust") < .5 {
		t.Fatal("second pilot blocked by other menu")
	}
	s.key(raw.KeyP)
	s.step(platform.Event{Kind: platform.EvKeyDown, Key: raw.KeyEvent{Scan: raw.KeyA}})
	for range 29 {
		s.step()
	}
	s.step(axis(0))
	for range 12 {
		s.step()
	}
	s.step(platform.Event{Kind: platform.EvKeyUp, Key: raw.KeyEvent{Scan: raw.KeyA}})
	if !s.field("unlocked").Bool() {
		t.Fatal("both switches failed to unlock gate")
	}
	s.pad(raw.PadStart)
	s.step(platform.Event{Kind: platform.EvPadRemoved, Pad: raw.PadEvent{ID: 64}})
	if s.world.Time.Paused() || a.Seat(1).Status != localplay.Reserved {
		t.Fatal("lost control after disconnect")
	}
}

func TestGameUIRelayTwinPads(t *testing.T) {
	s := startStation(t)
	a := actions.Of(s.world)
	s.tap(0x73)
	pair := func(kind platform.EventKind, b raw.PadButton) {
		s.step(platform.Event{Kind: kind, Pad: raw.PadEvent{ID: 64, Name: "Twin", Button: b}},
			platform.Event{Kind: kind, Pad: raw.PadEvent{ID: 65, Name: "Twin", Button: b}})
	}
	pair(platform.EvPadAdded, 0)
	for _, b := range []raw.PadButton{raw.PadStart, raw.PadA} {
		pair(platform.EvPadButtonDown, b)
		pair(platform.EvPadButtonUp, b)
	}
	if a.Seat(0).Status != localplay.Ready || a.Seat(1).Status != localplay.Ready || a.SessionOwner() != 0 {
		t.Fatal(a.Seat(0), a.Seat(1))
	}
	if err := a.RemapP(1, "View", 1, "Pad.X", "reject"); err == nil {
		t.Fatal("missing conflict")
	}
	if err := a.RemapP(1, "View", 1, "Pad.X", "swap"); err != nil {
		t.Fatal(err)
	}
	if a.GlyphP(0, "View") != "[Y]" || a.GlyphP(1, "View") != "[X]" {
		t.Fatal("cross-seat remap")
	}
	s.pad(raw.PadY)
	if a.Layout() != "vertical" {
		t.Fatal("owner layout shortcut")
	}
	s.step(platform.Event{Kind: platform.EvPadRemoved, Pad: raw.PadEvent{ID: 64}})
	if a.Seat(0).Status != localplay.Reserved || a.SessionOwner() != 1 {
		t.Fatal("ownership after disconnection")
	}
	s.step(platform.Event{Kind: platform.EvPadAdded, Pad: raw.PadEvent{ID: 64, Name: "Twin"}})
	s.pad(raw.PadStart)
	if a.Seat(0).Connected() {
		t.Fatal("seat stolen without confirmation")
	}
	s.pad(raw.PadStart)
	s.pad(raw.PadA)
	if a.Seat(0).Status != localplay.Ready || a.SessionOwner() != 1 {
		t.Fatal("wrong owner after rejoin")
	}
	if a.GlyphP(0, "View") != "[Y]" || a.GlyphP(1, "View") != "[X]" {
		t.Fatal("lost profile on rejoin")
	}
	button := raw.PadEvent{ID: 65, Button: raw.PadX}
	s.step(platform.Event{Kind: platform.EvPadButtonDown, Pad: button})
	s.step(platform.Event{Kind: platform.EvPadButtonUp, Pad: button})
	if a.Layout() != "horizontal" {
		t.Fatal("remapped action missed new owner")
	}
}

func TestGameUIRelayLoad(t *testing.T) {
	s := startStation(t)
	app := s.app
	app.Engine.SetService(persistence.StoreID, save.NewStore(t.TempDir()))
	s.tap(0x72)
	s.step()
	s.key(raw.KeyEnter)
	s.key(raw.KeySpace)
	s.step(platform.Event{Kind: platform.EvPadAdded, Pad: raw.PadEvent{ID: 64, Name: "Twin"}})
	s.pad(raw.PadStart)
	s.pad(raw.PadA)
	s.key(raw.KeyV)
	a := actions.Of(s.world)
	actors := [2]localplay.Seat{a.Seat(0), a.Seat(1)}
	if !actors[1].Connected() {
		t.Fatal("pad missing")
	}
	pilot := app.Scene.Handle(actors[1].Actor)
	saved := mathx.Vec2{X: 3.75}
	app.Scene.SetPosition(pilot, saved)
	s.pad(raw.PadStart)
	s.pad(raw.PadA)
	s.pad(raw.PadRight)
	s.pad(raw.PadA)
	s.step()
	checkSlot := func(open bool) {
		t.Helper()
		h := app.Scene.Handle(actors[1].Actor)
		for _, el := range gameui.Of(app.Engine.MainWorld()).Elements(h) {
			if el.Element.Lo == 0x17 {
				if el.Item != "Fuse" || el.Visible != open {
					t.Fatal("slot after save", el.Item, el.Visible, open)
				}
				return
			}
		}
		t.Fatal("pilot HUD missing")
	}
	checkSlot(true)
	if err := savegame.Of(s.world).Save("relay"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); !savegame.Of(s.world).Exists("relay"); {
		if time.Now().After(deadline) {
			t.Fatal("save stalled")
		}
		s.step()
		time.Sleep(time.Millisecond)
	}
	step := func() {
		if !app.Engine.Step(app.Driver()) || len(app.Scripts.Faults()) != 0 {
			t.Fatal("load failed", app.Scripts.Faults())
		}
	}
	for range 2 {
		app.Scene.SetPosition(app.Scene.Handle(actors[1].Actor), mathx.V2(-5, 0))
		service := savegame.Of(app.Engine.MainWorld())
		if err := service.Load("relay"); err != nil {
			t.Fatal(err)
		}
		for range 5 {
			step()
		}
		next := actions.Of(app.Engine.MainWorld())
		if next.Layout() != "vertical" || next.Seat(0) != actors[0] || next.Seat(1) != actors[1] || next.ActiveDevice(1) != 1 {
			t.Fatal("failed seat restoration", next.Layout(), next.Seat(0), next.Seat(1), next.ActiveDevice(1))
		}
		if got := app.Scene.Local(app.Scene.Handle(actors[1].Actor)).Position; got != saved {
			t.Fatal("pilot pose", got)
		}
		checkSlot(false)
	}
}
