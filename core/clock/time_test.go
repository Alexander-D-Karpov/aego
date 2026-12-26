package clock

import (
	"math"
	"testing"

	"go.akarpov.ru/aego/core/rewind"
)

const frame = 1.0 / 60

func run(t *Time, real float64, frames int) int {
	ticks := 0
	for range frames {
		p := t.Begin(real)
		exec := 0
		for range p.Steps {
			t.BeginTick()
			exec++
		}
		t.FinishTicks(exec)
		ticks += exec
	}
	return ticks
}

func TestScaleHalvesTicks(t *testing.T) {
	a, b := NewTime(Config{}), NewTime(Config{})
	b.SetScale(0.5)
	ta, tb := run(a, frame, 120), run(b, frame, 120)
	if ta != 120 || tb != 60 {
		t.Fatalf("ticks %d %d", ta, tb)
	}
	if a.FixedDelta() != b.FixedDelta() {
		t.Fatal("scale changed the fixed delta")
	}
}

func TestMaxStepsDropsTicks(t *testing.T) {
	tm := NewTime(Config{MaxFrameDelta: 1, MaxFixedSteps: 4})
	p := tm.Begin(0.1)
	for range p.Steps {
		tm.BeginTick()
	}
	tm.FinishTicks(p.Steps)
	if p.Steps != 4 || tm.DroppedSteps() != 2 {
		t.Fatalf("steps %d dropped %d", p.Steps, tm.DroppedSteps())
	}
	if a := tm.Alpha(); a < 0 || a >= 1 {
		t.Fatalf("alpha %v", a)
	}
	prof := tm.Profile()
	if !prof.StepBudgetLimited || prof.PlannedSteps != 4 || prof.ExecutedSteps != 4 {
		t.Fatalf("profile mismatch: %+v", prof)
	}
}

func TestClampsFrameDelta(t *testing.T) {
	tm := NewTime(Config{})
	p := tm.Begin(5)
	for range p.Steps {
		tm.BeginTick()
	}
	tm.FinishTicks(p.Steps)
	if tm.Span(Real).Delta != DefaultMaxFrameDelta || tm.ClampedTime() < 4.89 {
		t.Fatalf("real %v clamped %v", tm.Span(Real).Delta, tm.ClampedTime())
	}
}

func TestStepFixed(t *testing.T) {
	tm := NewTime(Config{})
	tm.SetPaused(true)
	if p := tm.Begin(frame); p.Steps != 0 || p.Update || !p.Paused {
		t.Fatalf("paused plan %+v", p)
	}
	tm.StepFixed()
	p := tm.Begin(frame)
	if p.Steps != 1 || p.Update {
		t.Fatalf("step fixed plan %+v", p)
	}
	tm.BeginTick()
	tm.FinishTicks(1)
	if p := tm.Begin(frame); p.Steps != 0 {
		t.Fatal("step repeated")
	}
}

func TestStepFrame(t *testing.T) {
	tm := NewTime(Config{})
	p0 := tm.Begin(frame)
	for range p0.Steps {
		tm.BeginTick()
	}
	tm.FinishTicks(p0.Steps)

	tm.SetPaused(true)
	tm.StepFrame()
	p := tm.Begin(frame)
	if !p.Update || p.Steps > 1 || tm.Span(Game).Delta <= 0 {
		t.Fatalf("step frame plan %+v", p)
	}
	for range p.Steps {
		tm.BeginTick()
	}
	tm.FinishTicks(p.Steps)
}

func TestPauseDoesNotAccumulate(t *testing.T) {
	tm := NewTime(Config{})
	tm.SetPaused(true)
	run(tm, frame, 600)
	tm.SetPaused(false)
	p := tm.Begin(frame)
	for range p.Steps {
		tm.BeginTick()
	}
	tm.FinishTicks(p.Steps)
	if p.Steps != 1 {
		t.Fatalf("resume steps %d", p.Steps)
	}
}

func TestDeterministic(t *testing.T) {
	a, b := NewTime(Config{}), NewTime(Config{})
	for i := range 500 {
		d := frame * float64(1+i%3) * 0.7
		pa, pb := a.Begin(d), b.Begin(d)
		for range pa.Steps {
			a.BeginTick()
		}
		a.FinishTicks(pa.Steps)
		for range pb.Steps {
			b.BeginTick()
		}
		b.FinishTicks(pb.Steps)
		if pa != pb || a.Alpha() != b.Alpha() || a.Tick() != b.Tick() {
			t.Fatalf("frame %d diverged", i)
		}
	}
}

func TestUpdatesFreezeWhilePaused(t *testing.T) {
	tm := NewTime(Config{})
	run(tm, frame, 10)
	tm.SetPaused(true)
	run(tm, frame, 30)
	if tm.Updates() != 10 || tm.Frame() != 40 {
		t.Fatalf("updates %d frames %d", tm.Updates(), tm.Frame())
	}
	tm.StepFrame()
	p := tm.Begin(frame)
	for range p.Steps {
		tm.BeginTick()
	}
	tm.FinishTicks(p.Steps)
	if tm.Updates() != 11 {
		t.Fatalf("step frame gave %d updates", tm.Updates())
	}
}

func TestStepFixedCountsAsFrame(t *testing.T) {
	tm := NewTime(Config{})
	tm.SetPaused(true)
	before, game := tm.Updates(), tm.Span(Game).Elapsed
	tm.StepFixed()
	p := tm.Begin(frame)
	for range p.Steps {
		tm.BeginTick()
	}
	tm.FinishTicks(p.Steps)
	if tm.Updates() != before+1 || tm.Span(Game).Elapsed <= game {
		t.Fatalf("updates %d, game %v", tm.Updates(), tm.Span(Game).Elapsed)
	}
	tm.Begin(frame)
	if tm.Updates() != before+1 {
		t.Fatal("a paused frame without a step counted")
	}
}

// Interrupted multi-step frames record only actually executed ticks.
func TestInterruptedMultiTickAccounting(t *testing.T) {
	tm := NewTime(Config{FixedDelta: frame, MaxFrameDelta: 0.1, MaxFixedSteps: 4})
	p := tm.Begin(3 * frame)
	if p.Steps != 3 {
		t.Fatalf("expected 3 planned steps, got %d", p.Steps)
	}
	// Simulate breakpoint interrupting after the 1st tick.
	tm.BeginTick()
	tm.SetPaused(true)
	tm.FinishTicks(1)

	if tm.Tick() != 1 || tm.ExecutedSteps() != 1 {
		t.Fatalf("tick=%d executed=%d, want 1", tm.Tick(), tm.ExecutedSteps())
	}
	wantFixed := 1 * frame
	if math.Abs(tm.Span(Fixed).Elapsed-wantFixed) > 1e-9 {
		t.Fatalf("fixed elapsed=%v, want %v", tm.Span(Fixed).Elapsed, wantFixed)
	}
	if a := tm.Alpha(); a < 0 || a >= 1 {
		t.Fatalf("alpha out of range after interruption: %v", a)
	}
}

// Overlapping hitstops expire on monotonic time even at Scale=0 without losing the base scale.
func TestHitstopOverlapAndExpiry(t *testing.T) {
	tm := NewTime(Config{})
	tm.SetScale(1.0)

	tokA := tm.RequestHitstop("combat.heavy", 0.0, 0.05) // 3 frames at 60Hz
	tokB := tm.RequestHitstop("fx.slow", 0.25, 0.10)     // 6 frames at 60Hz
	if tokA == 0 || tokB == 0 {
		t.Fatal("expected valid hitstop tokens")
	}
	if tm.Scale() != 0.0 || !tm.HitstopActive() {
		t.Fatalf("expected scale 0 during zero-scale hitstop, got %v", tm.Scale())
	}

	// Change base speed while hitstop is active; restoring must not overwrite it.
	tm.SetScale(2.0)
	if tm.BaseScale() != 2.0 || tm.Scale() != 0.0 {
		t.Fatalf("base=%v active=%v", tm.BaseScale(), tm.Scale())
	}

	// Advance 2 frames: tokA (0.05s) still active even though GameTime is frozen (scale=0).
	run(tm, frame, 2)
	if tm.Tick() != 0 || tm.Scale() != 0.0 {
		t.Fatalf("expected 0 ticks during 0-scale hitstop, got tick=%d scale=%v", tm.Tick(), tm.Scale())
	}

	// Frame 3 reaches 0.05s monotonic -> tokA expires on next frame, tokB (0.25) remains active.
	run(tm, frame, 1)
	p := tm.Begin(frame)
	for range p.Steps {
		tm.BeginTick()
	}
	tm.FinishTicks(p.Steps)
	if tm.Scale() != 0.25 {
		t.Fatalf("expected tokB scale 0.25 after tokA expiry, got %v", tm.Scale())
	}

	// Release tokB early -> base scale 2.0 must be restored.
	if !tm.ReleaseHitstop(tokB) {
		t.Fatal("expected tokB release to succeed")
	}
	if tm.Scale() != 2.0 || tm.HitstopActive() {
		t.Fatalf("expected restored scale 2.0, got %v", tm.Scale())
	}
}

func TestHitstopCapacityPreservesEachOwner(t *testing.T) {
	tm := NewTime(Config{})
	var tokens [MaxHitstops]HitstopToken
	for i := range tokens {
		tokens[i] = tm.RequestHitstop("fixture", 0, float64(i+1))
		if tokens[i] == 0 {
			t.Fatal("free hitstop slot rejected")
		}
	}
	if tm.RequestHitstop("extra", 1, 2) != 0 {
		t.Fatal("overflowing request displaced an active owner")
	}
	for _, token := range tokens {
		if !tm.ReleaseHitstop(token) {
			t.Fatalf("accepted token %d no longer owns its slot", token)
		}
	}
	if tm.HitstopActive() || tm.RequestHitstop("later", .5, 1) == 0 {
		t.Fatal("released slots must be reusable")
	}
}

// SimulationBarrier freezes Game/Fixed without touching user pause or accruing debt.
func TestSimulationBarrier(t *testing.T) {
	tm := NewTime(Config{})
	run(tm, frame, 5)
	beforeTick := tm.Tick()
	beforeGame := tm.Span(Game).Elapsed

	tm.SetBarrier(true)
	for range 20 {
		p := tm.Begin(frame)
		if !p.Barrier || !p.Paused || p.Steps != 0 || tm.Paused() {
			t.Fatalf("unexpected barrier plan: %+v userPaused=%v", p, tm.Paused())
		}
		tm.FinishTicks(0)
	}
	if tm.Tick() != beforeTick || tm.Span(Game).Elapsed != beforeGame {
		t.Fatalf("barrier leaked time: tick=%d game=%v", tm.Tick(), tm.Span(Game).Elapsed)
	}
	tm.SetBarrier(false)
	p := tm.Begin(frame)
	for range p.Steps {
		tm.BeginTick()
	}
	tm.FinishTicks(p.Steps)
	if p.Steps != 1 {
		t.Fatalf("barrier accumulated debt: steps=%d", p.Steps)
	}
}

// The same fixed-tick inputs yield matching motion across 30/60/144 FPS caps.
func TestCrossFPSDeterminismAtSameTick(t *testing.T) {
	runToTick := func(renderFPS float64, targetTicks uint64) (pos float64, vel float64, tm *Time) {
		tm = NewTime(Config{FixedDelta: 1.0 / 60, MaxFrameDelta: 0.1, MaxFixedSteps: 8})
		dt := 1.0 / renderFPS
		for tm.Tick() < targetTicks {
			p := tm.Begin(dt)
			exec := 0
			for range p.Steps {
				tick := tm.BeginTick()
				exec++
				// Deterministic input injection on tick 15 and tick 45
				accel := 1.0
				if tick >= 15 && tick < 45 {
					accel = 4.0
				}
				vel += accel * tm.FixedDelta()
				pos += vel * tm.FixedDelta()
				if tm.Tick() == targetTicks {
					break
				}
			}
			tm.FinishTicks(exec)
		}
		return pos, vel, tm
	}

	p30, v30, _ := runToTick(30, 120)
	p60, v60, _ := runToTick(60, 120)
	p144, v144, _ := runToTick(144, 120)

	if p30 != p60 || p60 != p144 || v30 != v60 || v60 != v144 {
		t.Fatalf("simulation diverged across FPS caps: 30=(%v,%v) 60=(%v,%v) 144=(%v,%v)",
			p30, v30, p60, v60, p144, v144)
	}
}

func TestSimulationHashAtSameTickAcrossFPS(t *testing.T) {
	var want [32]byte
	for i, fps := range []float64{30, 60, 144} {
		tm := NewTime(Config{FixedDelta: 1.0 / 60, MaxFrameDelta: 0.1, MaxFixedSteps: 8})
		for tm.Tick() < 120 {
			plan := tm.Begin(1 / fps)
			executed := 0
			for range plan.Steps {
				tm.BeginTick()
				executed++
				if tm.Tick() == 120 {
					break
				}
			}
			tm.FinishTicks(executed)
		}
		h := rewind.NewHasher()
		tm.SimulationHash(h)
		if got := h.Sum(); i == 0 {
			want = got
		} else if got != want {
			t.Fatalf("simulation hash differs at %v FPS: %x, want %x", fps, got, want)
		}
	}
}

func TestResumeAfterThirtySecondStall(t *testing.T) {
	for _, paused := range []bool{false, true} {
		tm := NewTime(Config{})
		tm.SetScale(2)
		tm.SetPaused(paused)
		tm.RequestHitstop("impact", 0, 5)
		if tm.Scale() != 0 {
			t.Fatal("hitstop did not start")
		}
		steps := run(tm, 30, 1)
		profile := tm.Profile()
		if tm.HitstopActive() || tm.Paused() != paused || tm.BaseScale() != 2 || profile.ClampedTime != 30-DefaultMaxFrameDelta {
			t.Fatalf("resume paused=%v: %+v", paused, profile)
		}
		if profile.EffectiveScale != float64(steps)*tm.FixedDelta()/30 {
			t.Fatalf("rate excluded stalled time: %+v", profile)
		}
		if paused {
			if steps != 0 || profile.DroppedSteps != 0 {
				t.Fatalf("paused resume advanced simulation: %+v", profile)
			}
			tm.StepFixed()
			if run(tm, frame, 1) != 1 || run(tm, frame, 1) != 0 {
				t.Fatal("manual step after resume did not run exactly once")
			}
			tm.SetPaused(false)
		} else if steps != DefaultMaxSteps || !profile.StepBudgetLimited || profile.DroppedSteps == 0 {
			t.Fatalf("unbounded catch-up: %+v", profile)
		}
		if run(tm, frame, 1) != 2 {
			t.Fatalf("next frame retained stalled time: %+v", tm.Profile())
		}
	}
}

func TestReplayHitstopDeadlineAcrossClockEpochs(t *testing.T) {
	source := NewTime(Config{})
	run(source, 10, 1)
	token := source.RequestHitstop("combat", 0, 1)
	run(source, .75, 1)
	replay := NewTime(Config{})
	replay.RestoreHitstops(source.Hitstops(), source.Monotonic())
	run(replay, .20, 1)
	if !replay.HitstopActive() {
		t.Fatal("restored hitstop expired early")
	}
	run(replay, .06, 1)
	if replay.HitstopActive() || replay.ReleaseHitstop(token) {
		t.Fatal("replay used deadline from the source epoch")
	}
	if next := replay.RequestHitstop("next", 0, 1); next != token+1 {
		t.Fatal("replay lost sequence", next)
	}
}

func TestFastForwardProfileAtRenderCaps(t *testing.T) {
	for _, test := range []struct {
		fps, limit, steps int
		speed             float64
	}{{60, 4, 4, 4}, {30, 4, 4, 2}, {60, 8, 8, 8}} {
		tm := NewTime(Config{MaxFixedSteps: test.limit})
		tm.SetScale(8)
		for range test.fps {
			run(tm, 1/float64(test.fps), 1)
		}
		p := tm.Profile()
		if p.RequestedScale != 8 || p.EffectiveScale != test.speed || p.ExecutedSteps != test.steps || int(tm.Tick()) != test.steps*test.fps || p.StepBudgetLimited != (test.speed < 8) {
			t.Errorf("%+v: ticks=%d profile=%+v", test, tm.Tick(), p)
		}
	}
}
