package input

import (
	"testing"

	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/platform"
	raw "go.akarpov.ru/aego/platform/input"
)

type barrierInputSample struct {
	pressed, held, released bool
}

type barrierInputObserver struct {
	service *Service
	samples *[]barrierInputSample
}

func (o barrierInputObserver) Run(*engine.Context) {
	*o.samples = append(*o.samples, barrierInputSample{
		pressed:  o.service.Pressed("Jump"),
		held:     o.service.Held("Jump"),
		released: o.service.Released("Jump"),
	})
}

func TestFixedQueuePreservesFourEdges(t *testing.T) {
	r := newRig(t, one(act("Jump", Button, "Key.Space")))
	for _, down := range []bool{true, false, true, false} {
		r.key(raw.KeySpace, down)
		r.frame(0, "Jump")
	}
	st := &r.s.states[0]
	if st.npend != 4 || st.pend != [maxPendEdges]uint8{evPress, evRelease, evPress, evRelease} {
		t.Fatalf("pending edges: %v (%d)", st.pend, st.npend)
	}
	for i := range 4 {
		r.s.Tick()
		wantPress := i%2 == 0
		if r.s.Pressed("Jump") != wantPress || r.s.Released("Jump") == wantPress || r.s.Held("Jump") != wantPress {
			t.Fatalf("tick %d: pressed=%v released=%v held=%v", i, r.s.Pressed("Jump"), r.s.Released("Jump"), r.s.Held("Jump"))
		}
		r.s.EndTick()
	}
	if st.npend != 0 || st.pend != [maxPendEdges]uint8{} {
		t.Fatalf("queue not cleared: %v (%d)", st.pend, st.npend)
	}
}

func TestFixedQueueDeduplicatesAndBoundsEdges(t *testing.T) {
	var st state
	for _, edge := range []uint8{evPress, evPress, evRelease, evRelease, evPress, evRelease, evPress} {
		st.push(edge)
	}
	if st.npend != maxPendEdges || st.pend != [maxPendEdges]uint8{evPress, evRelease, evPress, evPress} {
		t.Fatalf("pending edges: %v (%d)", st.pend, st.npend)
	}
}

func TestBarrierClearsEdgesAndSynchronizesHeld(t *testing.T) {
	a := act("Jump", Button, "Key.Space")
	a.Buffer = 1
	r := newRig(t, one(a))
	r.key(raw.KeySpace, true)
	r.frame(0, "Jump")
	if r.s.states[0].npend != 1 || !r.s.Buffered("Jump", 0) {
		t.Fatal("expected a pending buffered press before the barrier")
	}
	barrierFrame := func(barrier bool) {
		r.now += 1.0 / 60
		r.s.Frame(r.in, Clock{Real: r.now, Dt: 1.0 / 60, Game: r.now, Next: r.tick + 1, Barrier: barrier})
		r.in.BeginFrame()
	}
	barrierFrame(true)
	for range 10 {
		r.key(raw.KeySpace, false)
		barrierFrame(true)
		r.key(raw.KeySpace, true)
		barrierFrame(true)
	}
	st := &r.s.states[0]
	if !r.s.barrier || st.npend != 0 || st.pend != [maxPendEdges]uint8{} || st.bufLive || !st.fDown || st.fValue != st.value {
		t.Fatalf("barrier state: %+v", *st)
	}
	barrierFrame(false)
	r.s.Tick()
	if r.s.barrier || r.s.Pressed("Jump") || r.s.Released("Jump") || !r.s.Held("Jump") || r.s.Buffered("Jump", 0) {
		t.Fatalf("barrier release: pressed=%v released=%v held=%v buffered=%v", r.s.Pressed("Jump"), r.s.Released("Jump"), r.s.Held("Jump"), r.s.Buffered("Jump", 0))
	}
	r.s.EndTick()
	r.key(raw.KeySpace, false)
	if got := r.frame(1, "Jump"); got.released != 1 || got.held != 0 || got.pressed != 0 {
		t.Fatalf("release after barrier: %+v", got)
	}
	r.key(raw.KeySpace, true)
	if got := r.frame(1, "Jump"); got.pressed != 1 || got.held != 1 || got.released != 0 {
		t.Fatalf("press after barrier: %+v", got)
	}
}

func TestFrameSystemUsesWorldClockBarrier(t *testing.T) {
	w := engine.NewWorld("input-barrier")
	w.Input = &raw.State{}
	s := NewService(one(act("Jump", Button, "Key.Space")), UserKeys{})
	w.SetService(ServiceID, s)
	ctx := &engine.Context{World: w, Barrier: true}
	frameSystem{}.Run(ctx)
	if !s.clock.Barrier {
		t.Fatal("context barrier was not propagated without a clock")
	}
	ctx.Time = w.Time
	frameSystem{}.Run(ctx)
	if s.clock.Barrier {
		t.Fatal("clock barrier did not override context")
	}
	w.Time.SetBarrier(true)
	ctx.Barrier = false
	frameSystem{}.Run(ctx)
	if !s.clock.Barrier {
		t.Fatal("active clock barrier was not propagated")
	}
}

func TestBarrierInputThroughTickWorld(t *testing.T) {
	b := engine.NewBuilder(engine.Config{Headless: true, ResRoot: t.TempDir(), UserRoot: t.TempDir()})
	s := NewService(one(act("Jump", Button, "Key.Space")), UserKeys{})
	var samples []barrierInputSample
	for _, d := range []engine.SystemDesc{
		{ID: SystemFrame, Phase: engine.PhaseInput, System: frameSystem{}},
		{ID: SystemTick, Phase: engine.PhaseFixedBegin, System: tickSystem{}},
		{ID: "test.observe", Phase: engine.PhasePhysics, System: barrierInputObserver{service: s, samples: &samples}},
		{ID: SystemTickEnd, Phase: engine.PhaseFixedEnd, System: tickEndSystem{}},
	} {
		if err := b.Registry().Systems().Register(d); err != nil {
			t.Fatal(err)
		}
	}
	e, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	w := engine.NewWorld("input-barrier")
	w.Time.Configure(e.TimeConfig())
	w.Input = &raw.State{}
	w.SetService(ServiceID, s)
	frame := func() {
		e.TickWorld(w, engine.ScopePlay, 1.0/60)
		w.Input.BeginFrame()
	}
	key := func(down bool) {
		kind := platform.EvKeyUp
		if down {
			kind = platform.EvKeyDown
		}
		platform.ApplyInput(w.Input, platform.Event{Kind: kind, Key: raw.KeyEvent{Scan: raw.KeySpace}})
	}
	key(true)
	frame()
	w.Time.SetBarrier(true)
	key(false)
	frame()
	key(true)
	frame()
	if len(samples) != 1 {
		t.Fatalf("fixed systems ran during barrier: %+v", samples)
	}
	w.Time.SetBarrier(false)
	frame()
	key(false)
	frame()
	key(true)
	frame()
	want := []barrierInputSample{
		{pressed: true, held: true},
		{held: true},
		{released: true},
		{pressed: true, held: true},
	}
	if len(samples) != len(want) {
		t.Fatalf("fixed samples: got %+v, want %+v", samples, want)
	}
	for i := range want {
		if samples[i] != want[i] {
			t.Fatalf("fixed sample %d: got %+v, want %+v", i, samples[i], want[i])
		}
	}
}

func TestKeyframeRetainsAndHashesBarrierAndAllPendingEdges(t *testing.T) {
	s := newRig(t, one(act("Jump", Button, "Key.Space"))).s
	st := &s.states[0]
	st.pend = [maxPendEdges]uint8{evPress, evRelease, evPress, evRelease}
	st.npend = maxPendEdges
	s.barrier, s.fixed, s.clock.Barrier = true, true, true
	hash := func() [32]byte {
		h := rewind.NewHasher()
		s.Hash(h)
		return h.Sum()
	}
	want := hash()
	for i := range st.pend {
		st.pend[i] ^= evPress | evRelease
		if hash() == want {
			t.Fatalf("pending edge %d missing from hash", i)
		}
		st.pend[i] ^= evPress | evRelease
	}
	st.npend--
	if hash() == want {
		t.Fatal("pending count missing from hash")
	}
	st.npend++
	s.barrier = false
	if hash() == want {
		t.Fatal("barrier missing from hash")
	}
	s.barrier = true
	key := s.Capture(nil)
	st.pend, st.npend = [maxPendEdges]uint8{}, 0
	s.barrier, s.fixed, s.clock.Barrier = false, false, false
	s.Restore(key)
	if hash() != want || !s.barrier || !s.fixed || !s.clock.Barrier || s.states[0].npend != maxPendEdges || s.states[0].pend != [maxPendEdges]uint8{evPress, evRelease, evPress, evRelease} {
		t.Fatal("keyframe did not restore the barrier and queue")
	}
}

func TestReplayKeyRestoresFixedEdges(t *testing.T) {
	r := newRig(t, one(act("Jump", Button, "Key.Space")))
	r.s.Record(RecordMeta{FixedHz: 60})
	for _, down := range []bool{true, false, true, false} {
		r.key(raw.KeySpace, down)
		r.frame(0, "Jump")
	}
	r.frame(4, "Jump")
	recording := r.s.StopRecording()
	if _, err := r.s.Replay(recording); err != nil {
		t.Fatal(err)
	}
	step := func(pressed, released bool) {
		t.Helper()
		r.s.Tick()
		if r.s.Pressed("Jump") != pressed || r.s.Held("Jump") != pressed || r.s.Released("Jump") != released {
			t.Fatalf("fixed input: pressed=%v held=%v released=%v", r.s.Pressed("Jump"), r.s.Held("Jump"), r.s.Released("Jump"))
		}
		r.s.EndTick()
	}
	step(true, false)
	key := r.s.Capture(nil)
	for range 2 {
		step(false, true)
		step(true, false)
		step(false, true)
		step(false, false)
		r.s.Restore(key)
	}
	r.s.StopReplay()
	key = r.s.Capture(key)
	if _, err := r.s.Replay(recording); err != nil {
		t.Fatal(err)
	}
	r.s.Restore(key)
	step(true, false)
}
