package integration

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/platform"
	raw "go.akarpov.ru/aego/platform/input"
)

func TestDialogueRewindRelayDecision(t *testing.T) {
	isolatedReadingProfile(t)
	s, pc := rewindSessionAt(t, copyExample(t, "last-signal"), 0)
	pc.SetKeyEvery(41)
	in := s.Host.Engine.Input()
	tick := func(ev ...platform.Event) {
		t.Helper()
		in.BeginFrame()
		for _, e := range ev {
			platform.ApplyInput(in, e)
		}
		pc.Tick(1.0 / 60)
		if pc.State() != play.Playing {
			t.Fatal(pc.State(), pc.Timeline())
		}
	}
	wait := func(action string) gameui.ElementInfo {
		t.Helper()
		for range 45 {
			sc := pc.Scene()
			for _, el := range gameui.Of(pc.World()).Elements(sc.Find(sc.Root(), "Receiver")) {
				if el.Action == action && el.Visible && el.Enabled && el.Interactive {
					return el
				}
			}
			tick()
		}
		t.Fatal("missing", action, pc.Timeline())
		return gameui.ElementInfo{}
	}
	tap := func(action string) {
		t.Helper()
		el := wait(action)
		host := gameui.Of(pc.World())
		pos, err := host.ClickPoint(gameui.Address{Element: el.Element.String()})
		if err != nil {
			t.Fatal(err, action, host.InputSize())
		}
		for _, kind := range []platform.EventKind{platform.EvMouseDown, platform.EvMouseUp} {
			tick(platform.Event{Kind: kind, Mouse: raw.MouseEvent{Pos: pos, Button: raw.MouseLeft}})
		}
		for range 6 {
			tick()
		}
	}
	for range 6 {
		tick()
	}
	if wait("language").Text == "EN" {
		tap("language")
	}
	for _, a := range []string{"call", "reveal", "call", "first", "relayA", "relayB", "talk", "skip"} {
		tap(a)
	}
	wait("option0")
	wait("option1")
	offered := pc.Timeline().Cursor
	tap("option0")
	wait("skip")
	check := func(coins, reward int64, open bool) {
		t.Helper()
		game := savegame.Of(pc.World())
		money, _ := game.Global("coins")
		issued, _ := game.Global("rewardCount")
		gate, _ := game.Global("gateOpen")
		if money.Int != coins || issued.Int != reward || gate.Bool != open {
			t.Fatalf("at %+v: %d coins, %d payouts, gate %t", pc.Timeline(), money.Int, issued.Int, gate.Bool)
		}
	}
	for range 300 {
		tick()
	}
	before := pc.Timeline().Cursor
	check(7, 0, true)
	for range 60 {
		tick()
	}
	after := pc.Timeline().Cursor
	check(12, 1, true)
	seek := func(frame int) {
		t.Helper()
		if err := pc.Seek(frame); err != nil {
			t.Fatal(frame, err, pc.Timeline())
		}
		if pc.State() != play.Paused || pc.Timeline().Cursor != frame {
			t.Fatal(pc.Timeline())
		}
		if a := audio.Of(pc.World()); a != nil {
			a.EachVoice(func(v audio.VoiceInfo) {
				if !v.Loop {
					t.Fatal("unexpected replay audio", v)
				}
			})
		}
	}
	seek(before)
	check(7, 0, true)
	seek(after)
	check(12, 1, true)
	seek(offered)
	check(7, 0, false)
	pc.Pause()
	pc.SetCapture(true, mathx.Vec2{}, mathx.Vec2{X: 1e6, Y: 1e6})
	tap("option1")
	if tl := pc.Timeline(); tl.Frames >= before || tl.Frames != tl.Cursor {
		t.Fatal("stale future", tl)
	}
	for range 520 {
		tick()
	}
	check(7, 0, false)
	if v, _ := savegame.Of(pc.World()).Global("status"); v.Str != "Sealed" {
		t.Fatal("lost alternate decision", v)
	}
	if v, _ := savegame.Of(pc.World()).Global("arrivals"); v.Int != 0 {
		t.Fatal("phantom transition", v)
	}
	seek(after)
	check(7, 0, false)
}
