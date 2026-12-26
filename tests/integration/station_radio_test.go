package integration

import (
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/modules/gameui"
	actions "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/platform"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/tools/stationradio"
)

func TestStationRadio(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Night watch")
	if err := stationradio.Create("../..", root); err != nil {
		t.Fatal(err)
	}
	if err := stationradio.Create("../..", root); err == nil {
		t.Fatal("overwrote a project")
	}
	s := openStationAt(t, root, 60)
	a := actions.Of(s.world)
	svc := narrative.Of(s.world)
	graph, err := ids.ParseAssetID("15e30000000000000000000000000001")
	if err != nil {
		t.Fatal(err)
	}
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
		t.Fatal("lobby", a.Seat(0), a.Seat(1))
	}
	pos := func(p int) float32 { return s.scene.Local(s.scene.Handle(a.Seat(p).Actor)).Position.X }
	steer := func(x float32) {
		s.step(platform.Event{Kind: platform.EvPadAxis, Pad: raw.PadEvent{ID: 64, Axis: raw.PadLeftX, Value: x}},
			platform.Event{Kind: platform.EvPadAxis, Pad: raw.PadEvent{ID: 65, Axis: raw.PadLeftX, Value: x}})
		for range 9 {
			s.step()
		}
	}
	state := func(seat int, phase dialogue.Phase) narrative.Observation {
		t.Helper()
		if f := s.app.Scripts.Faults(); len(f) > 0 {
			t.Fatalf("%s %s", f[0].Type, f[0].Fault.Message)
		}
		got, ok := svc.Observe(graph, seat)
		if !ok || got.State.Phase != phase {
			t.Fatalf("seat %d phase %q, want %q", seat, got.State.Phase, phase)
		}
		return got
	}
	label := func(seat int) string {
		t.Helper()
		h := s.scene.Find(s.scene.Root(), "Relay deck")
		if seat >= 0 {
			h = s.scene.Handle(a.Seat(seat).Actor)
		}
		for _, el := range gameui.Of(s.world).Elements(h) {
			if el.Name == "Radio" && el.Visible && !el.Invalid {
				return el.Text
			}
		}
		t.Fatal("missing radio label for", seat)
		return ""
	}
	for _, layout := range []string{"vertical", "horizontal", "shared"} {
		s.pad(raw.PadY)
		if a.Layout() != layout {
			t.Fatal(layout, a.Layout())
		}
		s.pad(raw.PadLB)
		state(0, dialogue.Line)
		if !strings.Contains(label(0), "P1 left") || label(1) != "" || label(-1) != "" {
			t.Fatal("private", label(0), label(1), label(-1))
		}
		x, y := pos(0), pos(1)
		steer(.6)
		h := s.scene.Handle(a.Seat(0).Actor)
		if s.scene.RenderWorld(h)[1] == 0 || s.scene.Local(h).Rotation != 0 || s.scene.RenderWorld(s.scene.Handle(a.Seat(1).Actor))[1] != 0 {
			t.Fatal("the private shot must affect only the transmitting pilot's presentation")
		}
		steer(0)
		if pos(0) != x || pos(1) <= y || s.world.Time.Paused() {
			t.Fatal("private steering", x, y, pos(0), pos(1))
		}
		s.pad(raw.PadLB)
		state(0, dialogue.End)
	}
	s.pad(raw.PadRB)
	first := state(0, dialogue.Choice)
	if len(first.Offers) != 2 || !strings.Contains(label(-1), "P1") || !strings.Contains(label(-1), "Transmit") {
		t.Fatal(first.Offers, label(-1))
	}
	x, y := pos(0), pos(1)
	steer(1)
	gate := s.scene.Find(s.scene.Root(), "Relay deck/Gate")
	if s.scene.RenderWorld(gate)[1] == 0 || s.scene.Local(gate).Rotation != 0 {
		t.Fatal("missing shared shot")
	}
	steer(0)
	if pos(0) != x || pos(1) != y {
		t.Fatal("crew steering", x, y, pos(0), pos(1))
	}
	other := func(b raw.PadButton) {
		p := raw.PadEvent{ID: 65, Button: b}
		s.step(platform.Event{Kind: platform.EvPadButtonDown, Pad: p})
		s.step(platform.Event{Kind: platform.EvPadButtonUp, Pad: p})
	}
	other(raw.PadLB)
	state(0, dialogue.Choice)
	if s.field("signals").Int() != 0 {
		t.Fatal("other pilot committed leader's choice")
	}
	s.step(platform.Event{Kind: platform.EvPadRemoved, Pad: raw.PadEvent{ID: 64}})
	s.step()
	after := state(1, dialogue.Choice)
	if _, ok := svc.Observe(graph, 0); ok || after.State.Run != first.State.Run || !strings.Contains(label(-1), "P2") {
		t.Fatal("decision not transferred", label(-1))
	}
	other(raw.PadLB)
	state(1, dialogue.End)
	if label(-1) != "Signal sent" || s.field("signals").Int() != 1 {
		t.Fatal("receipt", label(-1), s.field("signals").Int())
	}
	steer(-1)
	if pos(1) >= y || s.world.Time.Paused() {
		t.Fatal("control was not returned")
	}
}
