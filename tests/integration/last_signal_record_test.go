package integration

import (
	"fmt"
	"slices"
	"testing"

	"aego/contracts/voiceover"
	"aego/core/rewind"
	"aego/modules/gameui"
	actions "aego/modules/input"
	"aego/modules/narrative"
	"aego/modules/savegame"
	"aego/platform"
	"aego/platform/headless"
	raw "aego/platform/input"
)

func TestDialogueAirlockRecording(t *testing.T) {
	type command struct {
		Tick, Order uint64
		Action, Key string
	}
	meta := actions.RecordMeta{Project: "last-signal", Seed: 42, FixedHz: 60}
	var tape []byte
	var baseline []command
	type mark struct {
		Tick  uint64
		State [32]byte
	}
	var want []mark
	for _, fps := range []int{60, 30, 144} {
		for _, language := range []string{"en", "ru"} {
			for _, voice := range []bool{true, false} {
				t.Run(fmt.Sprintf("%d/%s/voice=%t", fps, language, voice), func(t *testing.T) {
					isolatedReadingProfile(t)
					app := openAtFrameRate(t, copyExample(t, "last-signal"), fps)
					w := app.Engine.MainWorld()
					if !voice {
						w.RemoveService(voiceover.ServiceID)
					}
					owner := app.Scene.Find(app.Scene.Root(), "Receiver")
					host, reader, game := gameui.Of(w), actions.Of(w), savegame.Of(w)
					if err := host.SetLanguage(language); err != nil {
						t.Fatal(err)
					}
					step := func() {
						t.Helper()
						if !app.Engine.Step(app.Driver()) || len(app.Scripts.Faults()) != 0 || host.ReplayError() != nil {
							t.Fatal(w.Time.Tick(), app.Engine.Err(), app.Scripts.Faults(), host.ReplayError())
						}
					}
					until := func(tick uint64) {
						t.Helper()
						for i := 0; w.Time.Tick() < tick && i < 1200; i++ {
							step()
						}
						if w.Time.Tick() != tick {
							t.Fatal(w.Time.Tick(), tick)
						}
					}
					until(2)
					var got []command
					off := host.Listen(owner, host.Elements(owner)[0].Placement, gameui.Applied, gameui.Bubble, func(ev *gameui.UIEvent) {
						got = append(got, command{ev.Tick, ev.Sequence, ev.Action, ev.Key})
					})
					if off == nil {
						t.Fatal("missing receiver")
					}
					defer off()
					live := tape == nil
					if live {
						reader.Record(meta)
					} else if m, err := reader.Replay(tape); err != nil || m != meta {
						t.Fatal(m, err)
					}
					var marks []mark
					checkpoint := func(at uint64) {
						t.Helper()
						until(at)
						h := rewind.NewHasher()
						narrative.Of(w).Hash(h)
						for _, name := range []string{"coins", "rewardCount", "status", "gateOpen", "arrivals", "relayMask", "unlocked", "inYard"} {
							v, ok := game.Global(name)
							h.Bool(ok)
							h.I64(v.Int)
							h.Bool(v.Bool)
							h.Bytes([]byte(v.Str))
						}
						marks = append(marks, mark{at, h.Sum()})
					}
					input := []struct {
						at     uint64
						action string
					}{
						{6, "call"}, {28, "reveal"}, {54, "call"}, {74, "first"}, {90, "relayA"}, {108, "relayB"}, {126, "talk"}, {146, "option0"}, {316, "skip"},
					}
					for _, a := range input {
						checkpoint(a.at)
						if !live {
							continue
						}
						var target gameui.ElementInfo
						for _, x := range host.Elements(owner) {
							if x.Action == a.action && x.Visible && x.Enabled && x.Interactive {
								target = x
								break
							}
						}
						if target.Action == "" {
							t.Fatal("missing", a, got)
						}
						pt, err := host.ClickPoint(gameui.Address{Element: target.Element.String()})
						if err != nil {
							t.Fatal(err)
						}
						for _, e := range []platform.EventKind{platform.EvMouseDown, platform.EvMouseUp} {
							app.Engine.Platform().(*headless.Platform).Push(platform.Event{Kind: e, Mouse: raw.MouseEvent{Pos: pt, Button: raw.MouseLeft}})
							step()
						}
					}
					checkpoint(400)
					if live {
						var err error
						tape, err = reader.FinishRecording()
						if err != nil || len(tape) == 0 || len(got) != len(input) {
							t.Fatal(got, err)
						}
						baseline, want = got, marks
					} else if !slices.Equal(got, baseline) {
						t.Fatalf("actions: %v, expected %v", got, baseline)
					}
					for i, m := range marks {
						if m != want[i] {
							t.Fatalf("state diverged at tick %d: %x vs %x", m.Tick, m.State, want[i].State)
						}
					}
					for k, n := range map[string]int64{"coins": 12, "rewardCount": 1, "arrivals": 1} {
						if v, _ := game.Global(k); v.Int != n {
							t.Fatal(k, v.Int, n)
						}
					}
				})
				if t.Failed() {
					return
				}
			}
		}
	}
}
