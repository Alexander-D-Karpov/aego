package integration

import (
	"fmt"
	"slices"
	"testing"

	"aego/modules/gameui"
	actions "aego/modules/input"
	"aego/platform"
	"aego/platform/headless"
	raw "aego/platform/input"
	"aego/schema"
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
