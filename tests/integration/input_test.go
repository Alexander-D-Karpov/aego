package integration

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/physics/components"
	settingsmod "go.akarpov.ru/aego/modules/settings"
	"go.akarpov.ru/aego/scene"
)

func actionsOf(t testing.TB, pf *platformer) *input.Service {
	t.Helper()
	s := input.Of(pf.app.Engine.MainWorld())
	if s == nil {
		t.Fatal("the play world has no input service")
	}
	return s
}

func digest(pf *platformer) uint64 {
	h := fnv.New64a()
	s := pf.app.Scene
	var buf [4]byte
	put := func(f float32) {
		binary.LittleEndian.PutUint32(buf[:], math.Float32bits(f))
		h.Write(buf[:])
	}
	for _, n := range s.PreOrder() {
		if n == s.Root() || !s.IsAlive(n) || s.Space(n) != scene.Space2D {
			continue
		}
		t := s.Local(n)
		put(t.Position.X)
		put(t.Position.Y)
		put(t.Rotation)
		if b, ok := scene.Get[components.Body2D](s, n); ok {
			put(b.Velocity.X)
			put(b.Velocity.Y)
			put(b.AngularVelocity)
		}
	}
	return h.Sum64()
}

func TestInjectionMovesPlayerWithoutSDL(t *testing.T) {
	pf := openPlatformer(t)
	s := actionsOf(t, pf)
	pf.step(30)
	x0 := pf.app.Scene.Local(pf.player).Position.X
	if err := s.Inject(31, "Move", 1); err != nil {
		t.Fatal(err)
	}
	pf.step(60)
	if pf.app.Scene.Local(pf.player).Position.X <= x0+0.5 {
		t.Fatal("injected Move did not move the player")
	}
	pf.noFaults(t)
}

func TestRecordReplayIsBitwiseEqual(t *testing.T) {
	first := openPlatformer(t)
	s := actionsOf(t, first)
	s.Record(input.RecordMeta{Project: "platformer", FixedHz: 60})
	for _, in := range []struct {
		tick uint64
		name string
		v    float32
	}{{10, "Move", 1}, {40, "Jump", 1}, {43, "Jump", 0}, {90, "Move", -1}, {150, "Move", 0}, {200, "Jump", 1}, {201, "Jump", 0}, {240, "Move", 1}} {
		if err := s.Inject(in.tick, in.name, in.v); err != nil {
			t.Fatal(err)
		}
	}
	first.step(300)
	data := s.StopRecording()
	want := digest(first)
	first.noFaults(t)

	second := openPlatformer(t)
	meta, err := actionsOf(t, second).Replay(data)
	if err != nil {
		t.Fatal(err)
	}
	if meta.FixedHz != 60 {
		t.Fatalf("meta %+v", meta)
	}
	second.step(300)
	if got := digest(second); got != want {
		t.Fatalf("replay diverged: %x != %x", got, want)
	}
}

func TestRecordedPlayerAtRenderCaps(t *testing.T) {
	const endTick = 180
	type state struct {
		position, velocity           mathx.Vec2
		grounded                     bool
		cratePosition, crateVelocity mathx.Vec2
		crateAwake                   bool
	}
	var recording []byte
	var baseline [3]state
	for _, run := range []struct {
		fps         int
		changeScale bool
	}{{60, false}, {30, false}, {144, false}, {30, true}, {60, true}, {144, true}} {
		fps := run.fps
		name := fmt.Sprintf("%dFPS", fps)
		if run.changeScale {
			name += "-half-then-double-speed"
		}
		t.Run(name, func(t *testing.T) {
			app := openAtFrameRate(t, copyExample(t, "platformer"), fps, combatModule{})
			player := app.Scene.Find(app.Scene.Root(), "Player")
			pid, ok := app.Scripts.InstanceOf(player, playerType)
			if !ok {
				t.Fatal("missing player controller")
			}
			pf := &platformer{app: app, player: player, pid: pid}
			// Drop a simulated body onto a separate platform while the replay drives the player.
			physBox(app.Scene, "ReplayFloor", mathx.V2(300, 12), mathx.V2(8, 1), components.Static, false)
			crate := physBox(app.Scene, "ReplayCrate", mathx.V2(300, 0), mathx.V2(1, 1), components.Dynamic, true)
			inputs := actionsOf(t, pf)
			if recording == nil {
				inputs.Record(input.RecordMeta{Project: "platformer", FixedHz: 60})
				for _, ev := range []struct {
					tick  uint64
					name  string
					value float32
				}{
					{30, "Move", 1}, {50, "Jump", 1}, {51, "Jump", 0}, {90, "Move", -1}, {135, "Move", 0},
				} {
					if err := inputs.Inject(ev.tick, ev.name, ev.value); err != nil {
						t.Fatal(err)
					}
				}
			} else if _, err := inputs.Replay(recording); err != nil {
				t.Fatal(err)
			}
			sample := 0
			sectionFrame := 0
			for frame := 0; frame < fps*5 && sample < len(baseline); frame++ {
				pf.step(1)
				tick := app.Engine.MainWorld().Time.Tick()
				if tick != uint64((sample+1)*endTick/len(baseline)) {
					continue
				}
				body, ok := scene.Get[components.Body2D](app.Scene, crate)
				if !ok {
					t.Fatal("missing replay crate at checkpoint")
				}
				got := state{position: app.Scene.WorldPosition(player), velocity: pf.motion().Velocity, grounded: pf.motion().Grounded, cratePosition: app.Scene.WorldPosition(crate), crateVelocity: body.Velocity, crateAwake: body.Awake}
				if tick == 60 && (got.crateVelocity.Y <= 0 || got.cratePosition.Y <= 0 || got.cratePosition.Y >= 11) {
					t.Fatalf("expected falling crate at tick %d: %+v", tick, got)
				}
				if tick == 180 && (math.Abs(float64(got.cratePosition.Y-11)) > .1 || math.Abs(float64(got.crateVelocity.Y)) > .1) {
					t.Fatalf("crate failed to settle on platform: %+v", got)
				}
				if recording == nil {
					baseline[sample] = got
				} else if got != baseline[sample] {
					t.Fatalf("tick %d: player state %+v, recorded %+v", tick, got, baseline[sample])
				}
				if run.changeScale {
					// Each section spans exactly sixty fixed ticks. Allow one render frame for the phase of the accumulator at the scale change.
					wantFrames := [3]int{fps, 2 * fps, fps / 2}[sample]
					if n := frame + 1 - sectionFrame; n < wantFrames-1 || n > wantFrames+1 {
						t.Fatalf("tick %d took %d frames, expected %d at %d FPS", tick, n, wantFrames, fps)
					}
					sectionFrame = frame + 1
					switch tick {
					case 60:
						app.Engine.MainWorld().Time.SetScale(0.5)
					case 120:
						app.Engine.MainWorld().Time.SetScale(2)
					}
				}
				sample++
			}
			if sample != len(baseline) {
				t.Fatalf("reached %d of %d tick checkpoints", sample, len(baseline))
			}
			if recording == nil {
				recording = inputs.StopRecording()
			}
			pf.noFaults(t)
		})
	}
}

func TestPlatformerPauseOpensSettings(t *testing.T) {
	pf := openPlatformer(t)
	s := actionsOf(t, pf)
	w := pf.app.Engine.MainWorld()
	view := settingsmod.Of(w)
	if view == nil {
		t.Fatal("the play world has no settings view")
	}
	pf.step(10)
	press := func(name string) {
		if err := s.Inject(0, name, 1); err != nil {
			t.Fatal(err)
		}
		pf.step(1)
		if err := s.Inject(0, name, 0); err != nil {
			t.Fatal(err)
		}
		pf.step(1)
	}
	press("Pause")
	if view.Opened() || !hudElement(t, pf.app, "Player", "1012").Focus[0] || !w.Time.Paused() {
		t.Fatalf("Pause must open the menu with Resume focused, paused %v", w.Time.Paused())
	}
	tick0 := w.Time.Tick()
	press(settingsmod.ActionToggle)
	if !view.InDocument() || !view.Opened() || !w.Time.Paused() || !slices.Contains(s.Contexts(), settingsmod.ContextView) {
		t.Fatalf("open %v paused %v stack %v", view.Opened(), w.Time.Paused(), s.Contexts())
	}
	tick := w.Time.Tick()
	pf.step(5)
	if w.Time.Tick() != tick {
		t.Fatal("fixed steps ran with the settings screen open")
	}
	press(settingsmod.ActionToggle)
	if view.Opened() || !w.Time.Paused() || w.Time.Tick() != tick0 {
		t.Fatalf("toggle did not return to pause: open %v paused %v", view.Opened(), w.Time.Paused())
	}
	press("Pause")
	if view.Opened() || w.Time.Paused() {
		t.Fatal("second Pause did not resume gameplay")
	}
	pf.noFaults(t)
}
