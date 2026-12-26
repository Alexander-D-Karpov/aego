package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/gameui"
	actions "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	raw "go.akarpov.ru/aego/platform/input"
)

func isolatedReadingProfile(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, root)
	}
}

func TestDialogueAutoReplay(t *testing.T) {
	type advance struct {
		Tick          uint64
		Action, Token string
	}
	var tape []byte
	var want []advance
	for _, fps := range []int{60, 30, 144} {
		live := tape == nil
		t.Run(fmt.Sprintf("record=%t/%d", live, fps), func(t *testing.T) {
			isolatedReadingProfile(t)
			app := openAtFrameRate(t, copyExample(t, "last-signal"), fps)
			w := app.Engine.MainWorld()
			host, reader := gameui.Of(w), actions.Of(w)
			owner := app.Scene.Find(app.Scene.Root(), "Receiver")
			tx := app.Settings.Begin()
			rate := int64(1)
			if live {
				rate = 34
			}
			for id, value := range map[string]schema.Value{"narrative.auto": schema.Bool(live), "narrative.rate": schema.Int64(rate), "narrative.hold": schema.Int64(500)} {
				if err := tx.SetID(id, value); err != nil {
					t.Fatal(err)
				}
			}
			if err := tx.Apply(); err != nil {
				t.Fatal(err)
			}
			step := func() {
				t.Helper()
				if !app.Engine.Step(app.Driver()) || len(app.Scripts.Faults()) > 0 || host.ReplayError() != nil {
					t.Fatal(app.Engine.Err(), app.Scripts.Faults(), host.ReplayError())
				}
			}
			until := func(tick uint64) {
				t.Helper()
				for frames := 0; w.Time.Tick() < tick && frames < 900; frames++ {
					step()
				}
				if w.Time.Tick() != tick {
					t.Fatal("expected tick", tick, w.Time.Tick())
				}
			}
			until(2)
			var got []advance
			off := host.Listen(owner, host.Elements(owner)[0].Placement, gameui.Applied, gameui.Bubble, func(ev *gameui.UIEvent) {
				got = append(got, advance{ev.Tick, ev.Action, ev.Key})
			})
			if off == nil {
				t.Fatal("missing owner")
			}
			defer off()
			meta := actions.RecordMeta{Project: "last-signal", Seed: 42, FixedHz: 60}
			if live {
				reader.Record(meta)
				pt, err := host.ClickPoint(gameui.Address{Element: "15100000000000000000000000000009"})
				if err != nil {
					t.Fatal(err)
				}
				for _, ev := range []platform.EventKind{platform.EvMouseDown, platform.EvMouseUp} {
					app.Engine.Platform().(*headless.Platform).Push(platform.Event{Kind: ev, Mouse: raw.MouseEvent{Pos: pt, Button: raw.MouseLeft}})
					step()
				}
			} else if m, err := reader.Replay(tape); err != nil || m != meta {
				t.Fatal(m, err)
			}
			until(280)
			if live {
				var err error
				tape, err = reader.FinishRecording()
				if err != nil || len(tape) == 0 {
					t.Fatal(err)
				}
				if len(got) != 2 || got[0].Action != "call" || got[1].Action != "call" || got[1].Tick < got[0].Tick+240 || got[0].Token == got[1].Token {
					t.Fatal(got)
				}
				want = got
			} else if !slices.Equal(got, want) {
				t.Fatal("different accepted input", got, want)
			}
			for _, e := range host.Elements(owner) {
				if e.Action == "first" && e.Visible && e.Enabled {
					return
				}
			}
			t.Fatal("did not stop on the decision", got)
		})
		if t.Failed() {
			return
		}
	}
}

func TestDialogueHeldAdvance(t *testing.T) {
	for _, action := range []string{"Jump", "Attack"} {
		t.Run(action, func(t *testing.T) {
			isolatedReadingProfile(t)
			root := copyExample(t, "last-signal")
			file := filepath.Join(root, "project.aego")
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			const context = "context {name=Radio actions=["
			cfg := strings.Replace(string(data), context, `action {name=`+action+` type=button bind=["Key.Enter"]}
    `+context+action+",", 1)
			if err := os.WriteFile(file, []byte(cfg), 0644); err != nil {
				t.Fatal(err)
			}
			app := openAt(t, root)
			w := app.Engine.MainWorld()
			host, reader := gameui.Of(w), actions.Of(w)
			owner := app.Scene.Find(app.Scene.Root(), "Receiver")
			p := app.Engine.Platform().(*headless.Platform)
			var commands []string
			step := func() {
				t.Helper()
				if !app.Engine.Step(app.Driver()) || len(app.Scripts.Faults()) > 0 {
					t.Fatal(app.Engine.Err(), app.Scripts.Faults())
				}
			}
			for range 4 {
				step()
			}
			off := host.Listen(owner, host.Elements(owner)[0].Placement, gameui.Applied, gameui.Bubble, func(ev *gameui.UIEvent) {
				commands = append(commands, ev.Action)
			})
			if off == nil {
				t.Fatal("missing event route")
			}
			defer off()
			focus := func(want string) {
				t.Helper()
				for _, e := range host.Elements(owner) {
					if e.Focus[0] {
						if e.Visible && e.Enabled && e.Action == want {
							return
						}
						t.Fatalf("want focus %s, got %q (%q) after %v", want, e.Action, e.Text, commands)
					}
				}
				t.Fatalf("no focus, want %s after %v", want, commands)
			}
			key := func(kind platform.EventKind, repeat bool) {
				p.Push(platform.Event{Kind: kind, Key: raw.KeyEvent{Scan: raw.KeyEnter, Repeat: repeat}})
			}
			focus("call")
			for i, c := range []struct{ command, next string }{{"call", "reveal"}, {"reveal", "call"}, {"call", "first"}, {"first", ""}} {
				key(platform.EvKeyDown, false)
				for frame := range 42 {
					if frame >= 20 && frame%4 == 0 {
						key(platform.EvKeyDown, true)
					}
					step()
					if reader.Pressed(action) || reader.Held(action) {
						t.Fatalf("leaked %s on %s frame %d", action, c.command, frame)
					}
					if i == 3 && frame == 8 {
						app.Scene.SetEnabled(owner, false)
					}
				}
				key(platform.EvKeyUp, false)
				step()
				if len(commands) != i+1 || commands[i] != c.command {
					t.Fatalf("held %s: %v", c.command, commands)
				}
				if c.next != "" {
					focus(c.next)
				}
			}
			key(platform.EvKeyDown, false)
			step()
			if !reader.Pressed(action) || !reader.Held(action) {
				t.Fatalf("%s blocked after exiting", action)
			}
			key(platform.EvKeyUp, false)
			step()
		})
	}
}

func TestDialogueSubmitDevices(t *testing.T) {
	isolatedReadingProfile(t)
	app := openAt(t, copyExample(t, "last-signal"))
	p := app.Engine.Platform().(*headless.Platform)
	w := app.Engine.MainWorld()
	host, reader := gameui.Of(w), actions.Of(w)
	receiver := app.Scene.Find(app.Scene.Root(), "Receiver")
	step := func(events ...platform.Event) {
		t.Helper()
		for _, e := range events {
			p.Push(e)
		}
		for range 4 {
			if !app.Engine.Step(app.Driver()) || len(app.Scripts.Faults()) > 0 {
				t.Fatal(app.Engine.Err(), app.Scripts.Faults())
			}
		}
	}
	expect := func(action, button string) {
		t.Helper()
		hint := hudElement(t, app, "Receiver", "0041")
		want := button + "   Confirm"
		if hint.Text != want || !hint.Visible {
			t.Fatalf("expected %q, got %q (%v)", want, hint.Text, hint.Visible)
		}
		for _, e := range host.Elements(receiver) {
			if e.Focus[0] && e.Visible && e.Enabled && e.Action == action {
				return
			}
		}
		t.Fatalf("no focus on %q", action)
	}
	pad := func(id uint32, b raw.PadButton) {
		for _, kind := range []platform.EventKind{platform.EvPadButtonDown, platform.EvPadButtonUp} {
			step(platform.Event{Kind: kind, Pad: raw.PadEvent{ID: id, Button: b}})
		}
	}
	step()
	expect("call", "[Enter]")
	step(platform.Event{Kind: platform.EvPadAdded, Pad: raw.PadEvent{ID: 73, Name: "Relay"}})
	pad(73, raw.PadA)
	expect("reveal", "[A]")
	step(platform.Event{Kind: platform.EvPadRemoved, Pad: raw.PadEvent{ID: 73}})
	expect("reveal", "[Enter]")
	if !reader.BeginRebind("UISubmit", 0) {
		t.Fatal("cannot rebind submit")
	}
	exampleKey(app, raw.KeyK)
	step()
	if reader.Rebinding() || reader.RebindConflict() != "" {
		t.Fatal(reader.RebindConflict())
	}
	expect("reveal", "[K]")
	exampleKey(app, raw.KeyEnter)
	step()
	expect("reveal", "[K]")
	exampleKey(app, raw.KeyK)
	step()
	expect("call", "[K]")
	step(platform.Event{Kind: platform.EvPadAdded, Pad: raw.PadEvent{ID: 87, Name: "Relay"}})
	pad(87, raw.PadA)
	expect("first", "[A]")
	pad(87, raw.PadRight)
	expect("second", "[A]")
	exampleKey(app, raw.KeyLeft)
	step()
	expect("first", "[K]")
	exampleKey(app, raw.KeyK)
	step()
	if hudElement(t, app, "Receiver", "0041").Visible || !hudElement(t, app, "Receiver", "0017").Visible {
		t.Fatal("answer did not return to the relay")
	}
}
