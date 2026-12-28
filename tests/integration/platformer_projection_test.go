//go:build !js

package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	raw "go.akarpov.ru/aego/platform/input"
)

// Compare every fixed boundary exactly. Render count, interpolation, camera and wall time are presentation state.
type platformTick struct {
	Tick                           uint64
	Position, Velocity             mathx.Vec2
	Grounded                       bool
	Health                         int32
	Kills, Buttons, Sequence, Jump int64
}

const projectionTicks = 180

type platformTrace struct {
	Ticks    []platformTick
	Commands []gameui.Receipt
}

func TestPlatformerProjection(t *testing.T) {
	if input, fps := readReplayRequest(t); input != "" {
		var baseline platformTrace
		data, err := os.ReadFile(filepath.Join(input, "fixed.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(data, &baseline); err != nil {
			t.Fatal(err)
		}
		replayProjection(t, input, fps, baseline)
		return
	}
	dir := t.TempDir()
	base, _, _, record := runProjection(t, 60, nil)
	if len(base.Commands) != 2 || base.Ticks[projectionTicks-1].Buttons != 12 || base.Ticks[projectionTicks-1].Jump != 1 || base.Ticks[60].Position == base.Ticks[0].Position {
		t.Fatalf("invalid recording: %+v, first=%+v last=%+v", base.Commands, base.Ticks[0], base.Ticks[projectionTicks-1])
	}
	if !bytes.Contains(record, []byte("\nc ")) {
		t.Fatal("no saved command track")
	}
	data, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "fixed.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "run.aeinput"), record, 0600); err != nil {
		t.Fatal(err)
	}
	for _, fps := range []int{30, 60, 144} {
		t.Run(strconv.Itoa(fps), func(t *testing.T) {
			if !t.Run("same-process", func(t *testing.T) { replayProjection(t, dir, fps, base) }) {
				return
			}
			t.Run("fresh-process", func(t *testing.T) {
				runReplayChild(t, dir, fps, "projection passed")
			})
		})
	}
}

func replayProjection(t *testing.T, dir string, fps int, want platformTrace) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "run.aeinput"))
	if err != nil {
		t.Fatal(err)
	}
	got, zero, multi, _ := runProjection(t, fps, data)
	if zero < 1 || multi < 1 || len(got.Ticks) != len(want.Ticks) {
		t.Fatal(fps, zero, multi, len(got.Ticks))
	}
	for i, x := range got.Ticks {
		if x != want.Ticks[i] {
			t.Fatalf("tick %d got %+v expected %+v", i+1, x, want.Ticks[i])
		}
	}
	if !slices.Equal(got.Commands, want.Commands) {
		t.Fatalf("actions %+v expected %+v", got.Commands, want.Commands)
	}
	t.Logf("projection passed %d fps, ticks=%d zero-step=%d multi-step=%d commands=%v", fps, len(got.Ticks), zero, multi, got.Commands)
}

func runProjection(t *testing.T, fps int, record []byte) (platformTrace, int, int, []byte) {
	t.Helper()
	root := copyExample(t, "platformer")
	patch(t, filepath.Join(root, "assets/foundry.aeui"), `children=[node("14a10000000000000000000000001001")`, `children=[node("14a10000000000000000000000002001"),node("14a10000000000000000000000002002"),node("14a10000000000000000000000001001")`, `  panel "Vitals"`, `  button "One" version=1 id=node("14a10000000000000000000000002001") { rect=[40,140,110,42] text="One" action="first" scriptEvent=OnUICommand }
  button "Two" version=1 id=node("14a10000000000000000000000002002") { rect=[40,210,110,42] text="Two" action="second" scriptEvent=OnUICommand }
  panel "Vitals"`)
	patch(t, filepath.Join(root, "scripts/player/player.aes"), `script PlayerController {`, `script PlayerController {
	var buttons int
	var buttonSeq int
	var jumps int
	func OnUICommand(sender string, player int, action string, key string, value float, checked bool, sequence int, tick int) {
		if action == "first" { buttons = buttons * 10 + 1 }
		if action == "second" { buttons = buttons * 10 + 2 }
		buttonSeq = sequence
	}`, `m.Jump()`, `jumps++
		m.Jump()`)
	app := openAtFrameRate(t, root, fps, combatModule{})
	player := app.Scene.Find(app.Scene.Root(), "Player")
	pid, ok := app.Scripts.InstanceOf(player, playerType)
	if !ok {
		t.Fatal("missing controller")
	}
	pf := &platformer{app: app, player: player, pid: pid}
	reader := actionsOf(t, pf)
	w := app.Engine.MainWorld()
	ui := gameui.Of(w)
	ui.Trace(true)
	var history inputactions.FixedHistory
	live := record == nil
	if live {
		history = reader.StartFixedHistory()
	} else {
		if meta, err := reader.Replay(record); err != nil || meta.Seed != 42 || meta.FixedHz != 60 {
			t.Fatal(meta, err)
		}
	}
	out := platformTrace{}
	prev := w.AfterFixed
	w.AfterFixed = func() {
		if prev != nil {
			prev()
		}
		tick := w.Time.Tick()
		if live {
			history.ObserveTick(tick)
		}
		if tick <= projectionTicks {
			m := pf.motion()
			out.Ticks = append(out.Ticks, platformTick{tick, app.Scene.WorldPosition(player), m.Velocity, m.Grounded, pf.health().Current, pf.field("kills").Int(), pf.field("buttons").Int(), pf.field("buttonSeq").Int(), pf.field("jumps").Int()})
		}
	}
	zero, multi := 0, 0
	for frame := 0; frame < fps*8 && w.Time.Tick() < projectionTicks; frame++ {
		if live {
			switch frame {
			case 6, 7, 13, 14:
				el := hudElement(t, app, "Player", fmt.Sprint(2001+frame/10))
				screen := hudElement(t, app, "Player", "1000")
				scale := float32(app.Engine.Window().Metrics().LogicalW) / screen.Bounds.W
				kind := platform.EvMouseDown
				if frame == 7 || frame == 14 {
					kind = platform.EvMouseUp
				}
				app.Engine.Platform().(*headless.Platform).Push(platform.Event{Kind: kind, Mouse: raw.MouseEvent{Pos: el.Clip.Center().Scale(scale), Button: raw.MouseLeft, PointerID: 42, Touch: true}})
			case 24, 34, 36, 65:
				name, value := "Move", float32(1)
				if frame == 34 || frame == 36 {
					name = "Jump"
				}
				if frame == 36 || frame == 65 {
					value = 0
				}
				if err := reader.Inject(0, name, value); err != nil {
					t.Fatal(err)
				}
			}
		} else {
			// Exercise both extremes at each render cap before returning to normal speed.
			switch frame {
			case 2:
				w.Time.SetScale(.25)
			case 8:
				w.Time.SetScale(6)
			case 12:
				w.Time.SetScale(1)
			}
		}
		before := w.Time.Tick()
		pf.step(1)
		n := w.Time.Tick() - before
		if n == 0 && frame > 0 {
			zero++
		}
		if n > 1 {
			multi++
		}
	}
	pf.noFaults(t)
	if ui.ReplayError() != nil || len(out.Ticks) != projectionTicks {
		t.Fatal(ui.ReplayError(), len(out.Ticks))
	}
	for _, r := range ui.Receipts() {
		if r.Command {
			out.Commands = append(out.Commands, r)
		}
	}
	if live {
		var err error
		record, err = history.Prefix("mygame", 42, 60, projectionTicks)
		if err != nil {
			t.Fatal(err)
		}
	}
	return out, zero, multi, record
}
