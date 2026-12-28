//go:build !aego_runtime && !aego_try && !aego_playground

package runtime

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/debugger"
)

const debugSignal = `package game
script Reward {
	signal Pickup()
	var Order int
	func Ready() {
		Pickup.Connect(First)
		Pickup.Connect(Second)
	}
	func Update(dt float) {
		Order = Order * 10 + 1
		Pickup.Emit()
		Order = Order * 10 + 5
	}
	func First() {
		Order = Order * 10 + 2
		Check()
	}
	func Check() {
		Order = Order * 10 + 3
	}
	func Second() {
		Order = Order * 10 + 4
	}
}
`

func TestSignalDebugContinuation(t *testing.T) {
	for _, mode := range []string{"continue", "step", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			g, mod := newRigProgram(t, debugSignal, 1, true)
			defer g.rt.Close()
			h := attach(g.s, "Source", "game.Reward", schema.PropertyBag{})
			g.run(t)
			d := new(debugger.Session)
			defer d.Cancel()
			d.Bind(1, []*bytecode.Module{mod})
			line := strings.Count(debugSignal[:strings.Index(debugSignal, "Order = Order * 10 + 3")], "\n") + 1
			d.Toggle(debugger.Position{File: "game/main.aes", Line: line})
			order := func() int64 { return g.field(t, h, "game.Reward", "Order").Int() }
			drive := func() { d.Drive(g.rt.Machine(), g.frame) }
			drive()
			st := d.Stopped()
			if st == nil || len(st.Stack) != 3 || order() != 12 {
				t.Fatal(st, order())
			}
			for range 10 {
				drive()
			}
			if order() != 12 {
				t.Fatal("second handler ran while paused")
			}
			if mode == "cancel" {
				d.Cancel()
				if order() != 12 || g.rt.Machine().Busy() {
					t.Fatal(order())
				}
				return
			}
			if mode == "step" {
				if err := d.Resume(st.ID, debugger.Into, 0, debugger.Position{}); err != nil {
					t.Fatal(err)
				}
				drive()
				st = d.Stopped()
				if st == nil || order() != 123 {
					t.Fatal(st, order())
				}
			}
			if err := d.Resume(st.ID, debugger.Continue, 0, debugger.Position{}); err != nil {
				t.Fatal(err)
			}
			drive()
			if d.Stopped() != nil || order() != 12345 || g.ctx.Frame != 1 {
				t.Fatal(d.Stopped(), order(), g.ctx.Frame)
			}
		})
	}
}

func TestDebuggerFollowsSuspendedCoroutine(t *testing.T) {
	for _, wait := range []string{"frames(3)", "wait(0.75)", "waitUnscaled(0.75)", "fixed(3)", "other"} {
		t.Run(wait, func(t *testing.T) {
			src := `package game
script Task {
	var Done bool
	var Ticks int
	func Ready() { start Work() }
	func Update(dt float){ Ticks++ }
	func Child() coroutine {
		yield frames(3)
	}
	func Work() coroutine {
		other := start Child()
		yield ` + wait + `
		Done = true
	}
}
`
			g, mod := newRigProgram(t, src, 1, true)
			defer g.rt.Close()
			g.ctx.Dt = 0.25
			h := attach(g.s, "task", "game.Task", schema.PropertyBag{})
			g.run(t)
			d := new(debugger.Session)
			defer d.Cancel()
			d.Bind(1, []*bytecode.Module{mod})
			pos := debugger.Position{File: "game/main.aes", Line: 12}
			d.Toggle(pos)
			frame := func() { g.frame(); g.rt.FixedUpdate(&g.ctx); g.rt.CoroutinesUnscaled(&g.ctx) }
			d.Drive(g.rt.Machine(), frame)
			st := d.Stopped()
			if st == nil || st.Stack[0].Coroutine.IsZero() {
				t.Fatal(st)
			}
			d.Toggle(pos)
			if err := d.Resume(st.ID, debugger.Over, 0, debugger.Position{}); err != nil {
				t.Fatal(err)
			}
			d.Drive(g.rt.Machine(), frame)
			if d.Stopped() != nil || !strings.Contains(d.PendingStep(), " · ") {
				t.Fatal("lost wait", d.PendingStep(), d.Stopped())
			}
			saved := d.Suspended()
			if saved == nil || saved.Line != 12 || saved.Coroutine != st.Stack[0].Coroutine || len(saved.Variables) != 1 || saved.Variables[0].Name != "other" || g.rt.Machine().Busy() {
				t.Fatal("missing saved frame", saved)
			}
			for i := 0; i < 8 && d.Stopped() == nil; i++ {
				d.Drive(g.rt.Machine(), frame)
			}
			next := d.Stopped()
			if d.Suspended() != nil || next == nil || next.Stack[0].Line != 13 || next.Stack[0].Coroutine != st.Stack[0].Coroutine || next.Reason != "step" || g.field(t, h, "game.Task", "Done").Bool() {
				t.Fatal("wrong continuation", next)
			}
			if err := d.Resume(next.ID, debugger.Continue, 0, debugger.Position{}); err != nil {
				t.Fatal(err)
			}
			d.Drive(g.rt.Machine(), frame)
			if !g.field(t, h, "game.Task", "Done").Bool() || d.Active() {
				t.Fatal("completion")
			}
		})
	}
}

func TestStepEndsWhenOwnerGoesAway(t *testing.T) {
	const src = `package game
script Sleep {
 func Ready() { start SleepNow() }
 func SleepNow() coroutine {
  yield wait(10.0)
 }
}
`
	g, m := newRigProgram(t, src, 1, true)
	defer g.rt.Close()
	h := attach(g.s, "sleeper", "game.Sleep", schema.PropertyBag{})
	g.run(t)
	var ended []string
	d := debugger.Session{OnStepEnd: func(reason string) { ended = append(ended, reason) }}
	defer d.Cancel()
	d.Bind(1, []*bytecode.Module{m})
	pos := debugger.Position{File: "game/main.aes", Line: 5}
	d.Toggle(pos)
	d.Drive(g.rt.Machine(), g.frame)
	if !d.Waiting() {
		t.Fatal("no stop")
	}
	d.Toggle(pos)
	if err := d.Resume(d.Stopped().ID, debugger.Over, 0, debugger.Position{}); err != nil {
		t.Fatal(err)
	}
	d.Drive(g.rt.Machine(), g.frame)
	if !d.Following() {
		t.Fatal("did not follow coroutine")
	}
	g.s.Destroy(h)
	g.s.Flush()
	d.Drive(g.rt.Machine(), g.frame)
	if len(ended) != 1 || d.Active() || d.Suspended() != nil {
		t.Fatal(ended)
	}
}

func TestDebugFilters(t *testing.T) {
	for _, tc := range []struct {
		kind, name string
		order      int64
	}{
		{"signal", "Pickup", 1}, {"function", "Reward.First", 1}, {"function", "Reward.Check", 12}, {"event", "OnCollect", 12345},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(debugSignal, "func Update", "func OnCollect(){ Order = 99 }\n\tfunc Update", 1)
			g, mod := newRigProgram(t, src, 2, true, func(r *bind.Registry) {
				if err := r.Event(abi.EventDef{Name: "OnCollect"}); err != nil {
					t.Fatal(err)
				}
			})
			defer g.rt.Close()
			a := attach(g.s, "First", "game.Reward", schema.PropertyBag{})
			b := attach(g.s, "Second", "game.Reward", schema.PropertyBag{})
			g.run(t)
			s := new(debugger.Session)
			defer s.Cancel()
			q := debugger.Filter{Kind: tc.kind, Name: tc.name, Node: g.s.ID(b).String()}
			if err := s.SetFilter(q); err != nil {
				t.Fatal(err)
			}
			s.Bind(1, []*bytecode.Module{mod})
			if !s.FilterBound() {
				t.Fatal(q)
			}
			s.Drive(g.rt.Machine(), func() {
				g.frame()
				id := scriptevents.EventID(g.rt.evIndex["OnCollect"])
				g.rt.Emit(a, id, nil)
				g.rt.Emit(b, id, nil)
				g.rt.DispatchEvents(&g.ctx)
			})
			st := s.Stopped()
			if st == nil || st.Reason != tc.kind || st.Detail != tc.name || st.Stack[0].Node != q.Node {
				t.Fatalf("missing or incorrect stop %+v", st)
			}
			if v := g.field(t, b, "game.Reward", "Order").Int(); v != tc.order {
				t.Fatalf("before %d", v)
			}
			if err := s.Resume(st.ID, debugger.Continue, 0, debugger.Position{}); err != nil {
				t.Fatal(err)
			}
			s.Drive(g.rt.Machine(), func() { t.Fatal("unexpected second frame") })
			if s.Waiting() || g.rt.EventCalls() != 2 || g.field(t, b, "game.Reward", "Order").Int() != 99 || g.field(t, a, "game.Reward", "Order").Int() != 99 {
				t.Fatal("incorrect event delivery", s.Stopped(), g.rt.EventCalls())
			}
		})
	}
}
