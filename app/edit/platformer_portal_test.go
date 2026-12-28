package edit

import (
	"encoding/json"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/modules/camera"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/rt"
)

func TestPlatformerPortalKeepsKeyboardAndCamera(t *testing.T) {
	s, err := Open(platformerAuthoringProject(t), headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	pc := s.App.Play()
	if err := pc.StartProject(); err != nil {
		t.Fatal(err)
	}
	for range 35 {
		pc.Tick(1.0 / 60)
	}
	main := pc.Scene()
	pc.SetCapture(true, mathx.Vec2{}, mathx.V2(715, 1120))
	main.SetPosition(main.Find(main.Root(), "Player"), main.WorldPosition(main.Find(main.Root(), "CavernPortal")))
	for range 10 {
		pc.Tick(1.0 / 60)
		s.Step()
		if main != pc.Scene() {
			break
		}
	}
	sc := pc.Scene()
	if sc == nil || sc.Find(sc.Root(), "CavernTiles").IsZero() || !pc.Captured() {
		t.Fatal("portal lost game keyboard capture or destination")
	}
	player := sc.Find(sc.Root(), "Player")
	for range 30 {
		pc.Tick(1.0 / 60)
	}
	start := sc.WorldPosition(player)
	key := s.Engine.Input()
	key.ApplyKeyDown(input.KeyD, 0, 0, false)
	for range 30 {
		pc.Tick(1.0 / 60)
		key.BeginFrame()
	}
	moved := sc.WorldPosition(player)
	if moved.X-start.X < 1 {
		t.Fatalf("D after portal: %v -> %v", start, moved)
	}
	key.ApplyKeyDown(input.KeySpace, 0, 0, false)
	for range 8 {
		pc.Tick(1.0 / 60)
		key.BeginFrame()
	}
	if pos := sc.WorldPosition(player); pos.Y >= moved.Y-0.2 {
		t.Fatalf("Space after portal: %v -> %v", moved, pos)
	}
	target := sc.WorldPosition(player)
	svc := camera.Of(pc.World())
	if svc == nil {
		t.Fatal("missing camera service")
	}
	pool := rt.New(s.Engine.GPU(), gpu.TexSRGBA8, "test.cavern")
	output, err := pool.Resize(nil, 715, 1120, true)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	defer pool.Release(output)
	checkView := func(target mathx.Vec2) float32 {
		t.Helper()
		renderFrame(t, s, 715, 1120, func() { pc.Render(output) })
		v, ok := svc.View("")
		if !ok || !camera.Frame(v.Camera.Position, camera.ViewSize(v, 0)).Contains(target) {
			t.Fatalf("player %v outside camera, center %v", target, v.Camera.Position)
		}
		return v.Camera.Position.X
	}
	left := checkView(target)
	key.ApplyKeyUp(input.KeySpace, 0, 0)
	for i := range 600 {
		if i%36 == 0 {
			key.ApplyKeyDown(input.KeySpace, 0, 0, false)
		}
		if i%36 == 25 {
			key.ApplyKeyUp(input.KeySpace, 0, 0)
		}
		pc.Tick(1.0 / 60)
		key.BeginFrame()
		pos := sc.WorldPosition(player)
		center := checkView(pos)
		if pos.X >= 8 {
			if center <= left+4 {
				t.Fatalf("camera did not follow: %v -> %v", left, center)
			}
			return
		}
	}
	t.Fatalf("keyboard traversal stopped at %v", sc.WorldPosition(player))
}

func TestPlayRewindsOverlappingHitstops(t *testing.T) {
	s, err := Open(platformerAuthoringProject(t), headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	pc := s.App.Play()
	if err := pc.StartProject(); err != nil {
		t.Fatal(err)
	}
	const dt = 1.0 / 60
	pc.SetTimeScale(2)
	pc.Tick(dt)
	clock := pc.World().Time
	first := clock.RequestHitstop("impact", 0, .5)
	slow := clock.RequestHitstop("camera", .5, 2)
	if first == 0 || slow == 0 {
		t.Fatal("missing hitstop tokens")
	}
	pc.Tick(dt)
	stoppedFrame := pc.Timeline().Cursor
	stoppedTick := pc.Ticks()
	if !clock.ReleaseHitstop(first) {
		t.Fatal("could not release first token")
	}
	pc.SetTimeScale(1.5)
	pc.Tick(dt)
	slowFrame := pc.Timeline().Cursor
	pc.Tick(3)
	endFrame, endTick := pc.Timeline().Cursor, pc.Ticks()
	for _, test := range []struct {
		frame       int
		scale, base float64
		active      bool
	}{{stoppedFrame, 0, 2, true}, {slowFrame, .5, 1.5, true}, {endFrame, 1.5, 1.5, false}} {
		if err := pc.Seek(test.frame); err != nil {
			t.Fatal(err)
		}
		restored := pc.World().Time
		if pc.TimeScale() != test.base || restored.BaseScale() != test.base || restored.Scale() != test.scale || restored.HitstopActive() != test.active {
			t.Fatalf("frame %d: %+v", test.frame, restored.Profile())
		}
		if test.frame == stoppedFrame && pc.Ticks() != stoppedTick || test.frame == endFrame && pc.Ticks() != endTick {
			t.Fatalf("frame %d: tick %d", test.frame, pc.Ticks())
		}
	}
	if err := pc.Seek(slowFrame); err != nil {
		t.Fatal(err)
	}
	restored := pc.World().Time
	if restored.ReleaseHitstop(first) || !restored.ReleaseHitstop(slow) || restored.Scale() != 1.5 {
		t.Fatal("restored hitstop tokens do not match their owners")
	}
}

func TestEditorPlayReceivesUnclampedStall(t *testing.T) {
	s, err := Open(platformerAuthoringProject(t), headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	pc := s.App.Play()
	if err := pc.StartProject(); err != nil {
		t.Fatal(err)
	}
	game := pc.World().Time
	if game.RequestHitstop("impact", 0, 5) == 0 {
		t.Fatal("hitstop request failed")
	}
	host := s.Engine.MainWorld().Time
	host.Begin(30)
	s.App.Update(host.Span(clock.Game).Delta)
	profile := pc.Stats().Simulation
	if game.HitstopActive() || profile.ExecutedSteps != profile.MaxFixedSteps || profile.ClampedTime < 29 || profile.EffectiveScale != float64(profile.ExecutedSteps)*game.FixedDelta()/30 {
		t.Fatalf("nested world lost elapsed time or exceeded budget: %+v", profile)
	}
}

func TestPlatformerSceneHistory(t *testing.T) {
	s, err := Open(platformerAuthoringProject(t), headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	pc := s.App.Play()
	if err := pc.StartProject(); err != nil {
		t.Fatal(err)
	}
	const dt = 1.0 / 60
	for range 35 {
		pc.Tick(dt)
	}
	main := pc.Scene()
	oldVM := s.Scripts.last
	if previous, err := pc.SceneHistory(); err != nil || len(previous) != 1 {
		t.Fatal(previous, err)
	}
	main.SetPosition(main.Find(main.Root(), "Player"), main.WorldPosition(main.Find(main.Root(), "CavernPortal")))
	for range 10 {
		pc.Tick(dt)
		s.Step()
		if pc.Scene() != main {
			break
		}
	}
	for range 15 {
		pc.Tick(dt)
	}
	tl := pc.Timeline()
	if len(tl.Scenes) != 1 || tl.Scenes[0].From != "main" || tl.Scenes[0].To != "cavern" || tl.Scenes[0].Frame <= 35 {
		t.Fatalf("missing portal mark: %+v", tl)
	}
	arrival := tl.Scenes[0].Frame
	history, err := pc.SceneHistory()
	if err != nil || len(history) != 2 || history[0].Frame != 0 || history[1].Frame != arrival || history[1].Arrival.Portal.IsZero() || history[1].Arrival.Target.IsZero() || history[1].Arrival.Spawn != "entry" || history[0].Seed == history[1].Seed || history[1].Seed != pc.World().Random.Seed() {
		t.Fatalf("portal recording: %+v %v", history, err)
	}
	b, err := json.Marshal(history)
	var restored []play.RecordedScene
	if err != nil || json.Unmarshal(b, &restored) != nil || !slices.Equal(restored, history) {
		t.Fatalf("scene data did not roundtrip: %s", b)
	}
	pose := func() mathx.Vec2 { sc := pc.Scene(); return sc.WorldPosition(sc.Find(sc.Root(), "Player")) }
	end := pose()
	bad := history[1].Arrival
	bad.Seats = "invalid seats"
	activeVM := s.Scripts.last
	if activeVM == oldVM || activeVM == nil {
		t.Fatal("did not change VM")
	}
	if err := pc.LoadArrival(bad, nil); err == nil || s.Scripts.last != activeVM || pc.World() == nil || pc.ScriptStopped() || pose() != end || pc.Timeline().Cursor != tl.Frames {
		t.Fatal("failed portal replaced working VM", err)
	}

	for _, frame := range []int{25, arrival, tl.Frames, arrival - 1, tl.Frames, 25} {
		if err := pc.Seek(frame); err != nil {
			t.Fatal(err)
		}
		sc := pc.Scene()
		if sc.Find(sc.Root(), "CavernTiles").IsZero() != (frame < arrival) || pc.Timeline().Cursor != frame || !pc.Held() {
			t.Fatalf("frame %d: %+v", frame, pc.Timeline())
		}
		idx := 0
		if frame >= arrival {
			idx = 1
		}
		if pc.World().Random.Seed() != history[idx].Seed {
			t.Fatalf("wrong stream at frame %d", frame)
		}
		if frame == tl.Frames && pose() != end {
			t.Fatalf("replayed position %v, want %v", pose(), end)
		}
		s.Step()
		if sc != pc.Scene() {
			t.Fatal("stale portal callback replaced replay")
		}
	}
	pc.Pause()
	pc.Tick(dt)
	if next, err := pc.SceneHistory(); err != nil || len(next) != 1 {
		t.Fatal("branch retained transition", next, err)
	}
	if next := pc.Timeline(); next.Frames != 26 || len(next.Scenes) != 0 || next.Bytes >= tl.Bytes {
		t.Fatalf("branch kept old scene: %+v", next)
	}
}
