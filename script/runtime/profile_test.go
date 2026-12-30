//go:build !aego_runtime && !aego_try && !aego_playground

package runtime

import (
	"testing"
	"time"

	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/debugger"
)

const timingScript = `package game
script Runner {
	var Done bool
	func Ready() {start Work()}
	func Work() coroutine {
		yield fixed(20)
		Done = true
	}
}
@pause("whenPaused")
script Menu {
	var Visible bool
	func Update(dt float) {Visible = true}
}
`

func TestCoroutineProfile(t *testing.T) {
	g, mod := newRigProgram(t, timingScript, 2, true)
	defer g.rt.Close()
	runner := attach(g.s, "game", "game.Runner", schema.PropertyBag{})
	menu := attach(g.s, "menu", "game.Menu", schema.PropertyBag{})
	g.run(t)
	done := func() bool { return g.field(t, runner, "game.Runner", "Done").Bool() }
	var clock time.Duration
	calls := trace.NewCalls(16, func() time.Duration { clock += time.Microsecond; return clock })
	calls.Context.Generation = 1
	m := g.rt.Machine()
	m.Profile = calls
	s := new(debugger.Session)
	defer s.Cancel()
	s.Bind(1, []*bytecode.Module{mod})
	s.Toggle(debugger.Position{File: "game/main.aes", Line: 7})
	g.rt.FixedUpdate(&g.ctx)
	first := calls.Snapshot(nil)
	if len(first) != 2 || !first[1].Yielded || first[1].Resumed || first[1].Coroutine == 0 || first[1].Total != time.Microsecond || first[0].Self != 2*time.Microsecond || done() {
		t.Fatal("initial spans", first)
	}
	g.ctx.Paused = true
	clock += 2 * time.Second
	g.rt.UpdatePaused(&g.ctx)
	paused := calls.Snapshot(nil)
	if len(paused) != 3 || !paused[2].Paused || paused[2].Tick != 0 || paused[2].Self != time.Microsecond || !g.field(t, menu, "game.Menu", "Visible").Bool() || done() {
		t.Fatal("paused", paused)
	}
	g.ctx.Paused = false
	step := func() { g.rt.FixedUpdate(&g.ctx) }
	for tick := uint64(1); tick <= 20; tick++ {
		clock += time.Millisecond
		g.ctx.Tick = tick
		s.Drive(m, step)
		if s.Waiting() != (tick == 20) || done() {
			t.Fatal(tick, s.Stopped())
		}
	}
	st := s.Stopped()
	if st.Reason != "breakpoint" || st.Stack[0].Line != 7 || calls.Depth() != 1 {
		t.Fatal(st)
	}
	clock += time.Hour
	s.Drive(m, step)
	if done() || s.Stopped() != st || calls.Revision() != 3 {
		t.Fatal("advanced during stop")
	}
	if err := s.Resume(st.ID, debugger.Continue, 0, debugger.Position{}); err != nil {
		t.Fatal(err)
	}
	s.Drive(m, step)
	rows := calls.Snapshot(nil)
	if !done() || len(rows) != 4 || calls.Depth() != 0 || calls.Truncated != 0 || calls.Dropped != 0 {
		t.Fatal(rows)
	}
	last := rows[3]
	if last.Tick != 20 || last.Paused || last.Yielded || !last.Resumed || !last.MatchedYield || last.Coroutine != first[1].Coroutine || last.Suspended != 2020*time.Millisecond+4*time.Microsecond || last.DebugWait != time.Hour+time.Microsecond || last.Self != 2*time.Microsecond || last.Total != last.Self {
		t.Fatal("resume", rows)
	}
	t.Log("tick", last.Tick, "sleep", last.Suspended, "debugger", last.DebugWait, "self", last.Self, "paused menu", rows[2].Self)
}

func TestRecordingModes(t *testing.T) {
	b := prepare(t, 64, 0)
	defer b.rt.Close()
	m := b.rt.Machine()
	for range 5 {
		b.frame()
	}
	prev := b.rt.Stats()
	if prev.Update != 64 || prev.HostCalls == 0 {
		t.Fatal(prev)
	}
	const limit = 32
	record := trace.NewCalls(limit, nil)
	m.Profile = record
	b.frame()
	rows := record.Snapshot(nil)
	n := uint64(prev.Update) + uint64(prev.HostCalls)
	if len(rows) != limit || record.Dropped != n-limit || record.Depth() != 0 || record.Truncated != 0 {
		t.Fatal(len(rows), record.Dropped, n)
	}
	m.Profile = nil
	rev := record.Revision()
	b.frame()
	if record.Revision() != rev {
		t.Fatal("completed a call after detach")
	}
	b.rt.SetProfile(true)
	// A short frame can fit between two clock ticks on Windows.
	deadline := time.Now().Add(time.Second)
	for {
		b.frame()
		stats := b.rt.Stats().Types[0]
		if stats.Calls != 64 {
			t.Fatal(stats)
		}
		if stats.Time > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no timed frame after enabling profiling", stats)
		}
	}
	b.rt.SetProfile(false)
	m.Profile = record
	b.frame()
	if record.Revision() <= rev || record.Dropped != n*2-limit || len(record.Snapshot(rows)) != limit {
		t.Fatal("missing calls", record.Revision(), record.Dropped)
	}
	m.Profile = nil
	b.frame()
	if b.rt.Stats().Types[0].Time != 0 || b.rt.Stats().Instructions != prev.Instructions || len(b.rt.Faults()) != 0 {
		t.Fatal(b.rt.Stats())
	}
	t.Logf("%d calls in two frames, kept %d, dropped %d", n*2, limit, record.Dropped)
	b.rt.SetProfile(true)
	m.Profile = record
	if allocs := testing.AllocsPerRun(10, b.frame); allocs != 0 {
		t.Fatalf("warmed script and host trace allocated %g times per frame", allocs)
	}
}

func BenchmarkProfile2k(t *testing.B) {
	for _, mode := range []string{"off", "counters", "calls"} {
		t.Run(mode, func(t *testing.B) {
			b := prepare(t, 2000, 0)
			defer b.rt.Close()
			b.rt.SetProfile(mode != "off")
			var log *trace.Calls
			if mode == "calls" {
				log = trace.NewCalls(8192, nil)
				b.rt.Machine().Profile = log
			}
			for range 20 {
				b.frame()
			}
			t.ReportAllocs()
			t.ResetTimer()
			for range t.N {
				b.frame()
			}
			t.StopTimer()
			if len(b.rt.Faults()) != 0 {
				t.Fatal(b.rt.Faults()[0].Fault)
			}
			t.ReportMetric(float64(b.rt.Stats().Instructions), "instr/frame")
			if log != nil {
				t.ReportMetric(float64(log.Dropped), "dropped")
			}
		})
	}
}
