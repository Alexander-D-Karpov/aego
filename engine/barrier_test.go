package engine

import (
	"math"
	"testing"

	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/errs"
)

type barrierSample struct {
	paused, barrier bool
	dt              float64
}

type barrierSystem struct{ samples *[]barrierSample }

func (s barrierSystem) Run(ctx *Context) {
	*s.samples = append(*s.samples, barrierSample{paused: ctx.Paused, barrier: ctx.Barrier, dt: ctx.Dt})
}

func TestBarrierGatesSimulationModes(t *testing.T) {
	b := NewBuilder(Config{Headless: true, ResRoot: t.TempDir(), UserRoot: t.TempDir()})
	var normal, always, when, unbarred, fixed, input []barrierSample
	for _, d := range []SystemDesc{
		{ID: "barrier.normal", Phase: PhaseUpdate, Pause: PauseNormal, System: barrierSystem{&normal}},
		{ID: "barrier.always", Phase: PhaseUpdate, Pause: PauseAlways, System: barrierSystem{&always}},
		{ID: "barrier.when", Phase: PhaseUpdate, Pause: PauseWhenPaused, System: barrierSystem{&when}},
		{ID: "barrier.unbarred", Phase: PhaseUpdate, Pause: PauseAlwaysUnbarred, System: barrierSystem{&unbarred}},
		{ID: "barrier.fixed", Phase: PhasePhysics, System: barrierSystem{&fixed}},
		{ID: "barrier.input", Phase: PhaseInput, System: barrierSystem{&input}},
	} {
		if err := b.Registry().Systems().Register(d); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Registry().Systems().Register(SystemDesc{ID: "barrier.invalid", Phase: PhaseUpdate, Pause: PauseAlwaysUnbarred + 1, System: barrierSystem{&input}}); !errs.Has(err, errs.EngineSystemBad) {
		t.Fatalf("unknown pause mode: %v", err)
	}
	e, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	w := NewWorld("barrier-test")
	w.Time.Configure(e.TimeConfig())
	const dt = 1.0 / 60

	e.TickWorld(w, ScopePlay, dt)
	w.Time.SetPaused(true)
	e.TickWorld(w, ScopePlay, dt)
	w.Time.SetBarrier(true)
	plan := e.TickWorld(w, ScopePlay, dt)
	if !plan.Barrier || !plan.Paused || plan.Steps != 0 || !w.Time.Paused() {
		t.Fatalf("barrier plan %+v, user pause %v", plan, w.Time.Paused())
	}
	if len(normal) != 1 || len(always) != 3 || len(when) != 1 || len(unbarred) != 2 || len(fixed) != 1 || len(input) != 3 {
		t.Fatalf("counts normal=%d always=%d when=%d unbarred=%d fixed=%d input=%d", len(normal), len(always), len(when), len(unbarred), len(fixed), len(input))
	}
	if got := always[2]; !got.paused || !got.barrier || got.dt != 0 {
		t.Fatalf("barrier context %+v", got)
	}
	if got := input[2]; !got.barrier {
		t.Fatalf("input did not receive barrier: %+v", got)
	}

	w.Time.SetBarrier(false)
	e.TickWorld(w, ScopePlay, dt)
	if len(when) != 2 || len(unbarred) != 3 || !w.Time.Paused() {
		t.Fatalf("user pause changed when barrier lifted: when=%d unbarred=%d paused=%v", len(when), len(unbarred), w.Time.Paused())
	}
	w.Time.SetPaused(false)
	plan = e.TickWorld(w, ScopePlay, dt)
	if plan.Steps != 1 || len(normal) != 2 || len(fixed) != 2 || len(unbarred) != 4 {
		t.Fatalf("resume plan %+v, normal=%d fixed=%d unbarred=%d", plan, len(normal), len(fixed), len(unbarred))
	}
}

func TestInterruptedTicksFinalizeAccounting(t *testing.T) {
	b := NewBuilder(Config{Headless: true, ResRoot: t.TempDir(), UserRoot: t.TempDir()})
	e, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	w := NewWorld("interrupt-test")
	w.Time.Configure(e.TimeConfig())
	w.Break = func() bool { return true }
	const dt = 1.0 / 60
	plan := e.TickWorld(w, ScopePlay, 3*dt)
	profile := w.Time.Profile()
	if plan.Steps != 3 || profile.PlannedSteps != 3 || profile.ExecutedSteps != 1 || w.Time.Tick() != 1 || !w.Time.Paused() {
		t.Fatalf("plan %+v, profile %+v, tick=%d paused=%v", plan, profile, w.Time.Tick(), w.Time.Paused())
	}
	if math.Abs(profile.EffectiveScale-1.0/3) > 1e-9 {
		t.Fatalf("interrupted simulation rate: %+v", profile)
	}
	if math.Abs(w.Time.Span(clock.Fixed).Elapsed-dt) > 1e-9 || math.Abs(w.Time.Span(clock.Game).Elapsed-dt) > 1e-9 {
		t.Fatalf("elapsed fixed=%v game=%v", w.Time.Span(clock.Fixed).Elapsed, w.Time.Span(clock.Game).Elapsed)
	}
	if alpha := w.Time.Alpha(); alpha < 0 || alpha >= 1 {
		t.Fatalf("alpha outside [0,1): %v", alpha)
	}
}

func TestFramePublishesSimulationStats(t *testing.T) {
	e, _ := newTestEngine(t)
	defer e.Close()
	e.SetLockstep(true)
	if !e.Step(&testApp{}) {
		t.Fatalf("frame stopped: %v", e.Err())
	}
	s := e.Stats()
	if s.SimTime != s.UpdateTime || s.Sim.PlannedSteps != 1 || s.Sim.ExecutedSteps != 1 || s.Sim.BarrierActive {
		t.Fatalf("simulation stats: %+v", s)
	}
	e.MainWorld().Time.SetBarrier(true)
	if !e.Step(&testApp{}) {
		t.Fatalf("barrier frame stopped: %v", e.Err())
	}
	if s.SimTime != s.UpdateTime || !s.Sim.BarrierActive || s.Sim.PlannedSteps != 0 || s.Sim.ExecutedSteps != 0 {
		t.Fatalf("barrier stats: %+v", s)
	}
}

type fixedEndBarrier struct{}

func (fixedEndBarrier) Run(ctx *Context) { ctx.Time.SetBarrier(true) }

func TestStreamingDeadlineStopsCatchupAfterCommittedTick(t *testing.T) {
	b := NewBuilder(Config{Headless: true, ResRoot: t.TempDir(), UserRoot: t.TempDir()})
	var updates []barrierSample
	if err := b.Registry().Systems().Register(SystemDesc{ID: "hold", Phase: PhaseFixedEnd, System: fixedEndBarrier{}}); err != nil {
		t.Fatal(err)
	}
	if err := b.Registry().Systems().Register(SystemDesc{ID: "observe", Phase: PhaseUpdate, System: barrierSystem{&updates}}); err != nil {
		t.Fatal(err)
	}
	e, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	w := NewWorld("streaming")
	w.Time.Configure(e.TimeConfig())
	const dt = 1.0 / 60
	e.TickWorld(w, ScopePlay, 3*dt)
	e.TickWorld(w, ScopePlay, dt)
	if w.Time.Tick() != 1 || w.Time.Paused() || !w.Time.Barrier() || len(updates) != 1 || math.Abs(updates[0].dt-dt) > 1e-9 {
		t.Fatalf("tick=%d user pause=%v barrier=%v updates=%+v", w.Time.Tick(), w.Time.Paused(), w.Time.Barrier(), updates)
	}
}
