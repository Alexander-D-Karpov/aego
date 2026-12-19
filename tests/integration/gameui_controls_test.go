package integration

import (
	"testing"

	"aego/core/mathx"
	"aego/modules/gameui"
	actions "aego/modules/input"
	"aego/platform"
	"aego/platform/headless"
	raw "aego/platform/input"
)

type station struct {
	t    *testing.T
	step func(...platform.Event)
	get  func(uint64) gameui.ElementInfo
}

func startStation(t *testing.T) station {
	app, _ := openExample(t, "ui-coop")
	world := app.Engine.MainWorld()
	host := gameui.Of(world)
	input := actions.Of(world)
	root := app.Scene.Find(app.Scene.Root(), "Console")
	p := app.Engine.Platform().(*headless.Platform)
	step := func(events ...platform.Event) {
		t.Helper()
		for _, ev := range events {
			p.Push(ev)
		}
		if !app.Engine.Step(app.Driver()) {
			t.Fatal("step failed")
		}
		if err := host.ScreenError(root); err != nil {
			t.Fatal(err)
		}
		if len(app.Scripts.Faults()) != 0 {
			t.Fatal("script error")
		}
		if input.Pressed("Jump") || input.Held("Jump") || input.BufferedP(0, "Jump", 1) {
			t.Fatal("UI confirmation leaked to gameplay")
		}
	}
	step()
	return station{t: t, step: step, get: func(id uint64) gameui.ElementInfo {
		t.Helper()
		for _, x := range host.Elements(root) {
			if x.Element.Lo == id {
				return x
			}
		}
		t.Fatalf("unknown element %x", id)
		return gameui.ElementInfo{}
	}}
}

func (s station) pad(b raw.PadButton) {
	p := raw.PadEvent{ID: 64, Button: b}
	s.step(platform.Event{Kind: platform.EvPadButtonDown, Pad: p})
	s.step(platform.Event{Kind: platform.EvPadButtonUp, Pad: p})
}
func (s station) key(k raw.Scancode) {
	e := raw.KeyEvent{Scan: k}
	s.step(platform.Event{Kind: platform.EvKeyDown, Key: e})
	s.step(platform.Event{Kind: platform.EvKeyUp, Key: e})
}
func (s station) contact(id uint64, pointer int32, down, cancel bool) {
	s.t.Helper()
	x := s.get(id)
	if !x.Visible {
		s.t.Fatalf("%x is not visible", id)
	}
	kind := platform.EvMouseUp
	if down {
		kind = platform.EvMouseDown
	}
	s.step(platform.Event{Kind: kind, Mouse: raw.MouseEvent{Pos: x.Clip.Center().Scale(2), Button: raw.MouseLeft, PointerID: pointer, Touch: true, Cancelled: cancel}})
}
func (s station) tap(id uint64) { s.contact(id, 42, true, false); s.contact(id, 42, false, false) }
func TestGameUIScreenControllerOnly(t *testing.T) {
	s := startStation(t)
	s.step(platform.Event{Kind: platform.EvPadAdded, Pad: raw.PadEvent{ID: 64, Name: "fixture"}})
	s.pad(raw.PadDown)
	if !s.get(6).Focus[0] {
		t.Fatal("D-pad should reach settings")
	}
	s.pad(raw.PadA)
	if !s.get(9).Focus[0] || s.get(3).Interactive {
		t.Fatal("modal scope")
	}
	s.pad(raw.PadA)
	s.pad(raw.PadDown)
	s.pad(raw.PadA)
	if band := s.get(9); band.Open || band.Selection != "am" {
		t.Fatal("band", band)
	}
	s.pad(raw.PadRight)
	s.pad(raw.PadA)
	if s.get(0x10).Checked {
		t.Fatal("boost")
	}
	s.pad(raw.PadDown)
	s.pad(raw.PadRight)
	if got := s.get(0x12); got.Value != 45 {
		t.Fatal("power", got)
	}
	s.pad(raw.PadDown)
	s.pad(raw.PadDown)
	if !s.get(0x16).Focus[0] {
		t.Fatal("socket not selected")
	}
	s.pad(raw.PadLeft)
	s.pad(raw.PadA)
	s.pad(raw.PadRight)
	s.pad(raw.PadA)
	if s.get(0x15).Item != "" || s.get(0x16).Item != "Cell" {
		t.Fatal("controller transfer failed")
	}
	s.pad(raw.PadB)
	if s.get(7).Open || !s.get(6).Focus[0] {
		t.Fatal("return focus")
	}
}

func TestGameUIScreenTapCancelAndDrop(t *testing.T) {
	s := startStation(t)
	s.contact(6, 1, true, false)
	s.contact(6, 2, false, false)
	if s.get(7).Open || !s.get(6).Capture[0] {
		t.Fatal("second contact stole gesture")
	}
	s.contact(6, 1, false, true)
	if s.get(7).Open || s.get(6).Capture[0] {
		t.Fatal("cancel activated button")
	}
	s.contact(6, 1, true, false)
	s.step(platform.Event{Kind: platform.EvWindowFocusLost})
	if s.get(7).Open || s.get(6).Capture[0] {
		t.Fatal("blur activated button")
	}
	s.step(platform.Event{Kind: platform.EvWindowFocusGained})
	s.tap(6)
	s.tap(9)
	if !s.get(9).Open {
		t.Fatal("missing dropdown")
	}
	s.tap(0x10)
	if !s.get(0x10).Checked || s.get(9).Open {
		t.Fatal("outside click reached checkbox")
	}
	s.tap(0x10)
	if s.get(0x10).Checked {
		t.Fatal("touch toggle failed")
	}
	s.tap(0x15)
	s.tap(0x17)
	if s.get(0x15).Item != "Cell" || s.get(0x17).Item != "" {
		t.Fatal("invalid slot accepted")
	}
	s.tap(0x15)
	s.tap(0x16)
	if s.get(0x16).Item != "Cell" {
		t.Fatal("tap transfer failed")
	}
	s.contact(0x16, 4, true, false)
	s.contact(0x15, 4, false, false)
	if s.get(0x15).Item != "Cell" || s.get(0x16).Item != "" {
		t.Fatal("drag transfer failed")
	}
	s.contact(0x12, 4, true, false)
	s.step(platform.Event{Kind: platform.EvMouseUp, Mouse: raw.MouseEvent{PointerID: 4, Touch: true, Pos: mathx.Vec2{X: 1275, Y: 100}}})
	if s.get(0x12).Value != 100 {
		t.Fatal("captured endpoint")
	}
	s.tap(0x19)
	if !s.get(6).Focus[0] {
		t.Fatal("dialog did not close")
	}
}

func TestGameUIScreenEditByGrapheme(t *testing.T) {
	s := startStation(t)
	s.tap(6)
	s.tap(0x13)
	s.key(raw.KeyEnter)
	if !s.get(0x13).Invalid || !s.get(0x13).Editing {
		t.Fatal("invalid draft committed")
	}
	text := func(value string) {
		e := platform.Event{Kind: platform.EvTextInput}
		e.TextN = uint8(copy(e.Text[:], value))
		s.step(e)
	}
	text("A👩‍🚀é")
	s.key(raw.KeyBackspace)
	if got := s.get(0x13).Text; got != "A👩‍🚀" {
		t.Fatal(got)
	}
	s.key(raw.KeyBackspace)
	s.key(raw.KeyEnter)
	if x := s.get(0x13); x.Editing || x.Text != "A" {
		t.Fatal("commit", x)
	}
	s.tap(0x13)
	text("BC")
	s.key(raw.KeyEscape)
	if got := s.get(0x13).Text; got != "A" {
		t.Fatal("cancel", got)
	}
}
