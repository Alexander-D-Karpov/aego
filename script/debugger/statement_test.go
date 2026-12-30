//go:build !aego_runtime && !aego_playground && !aego_try

package debugger

import (
	"strings"
	"testing"
	"unicode/utf8"

	"go.akarpov.ru/aego/script/vm"
)

func (b *boundary) check(t *testing.T, line int, reason string) *Stop {
	t.Helper()
	b.run()
	st := stopped(t, b.Session, line, reason)
	if b.done != 0 || b.calls != b.depth || !b.m.Busy() {
		t.Fatal("invalid continuation", b.done, b.calls)
	}
	if b.depth != 0 {
		last := st.Stack[len(st.Stack)-1]
		if last.Function != "Main" || last.Host != "Run" {
			t.Fatal("lost callback", last)
		}
	}
	for range 3 {
		b.run()
		if b.Stopped() != st || b.m.Remaining() != st.Remaining {
			t.Fatal("waiting changed VM state")
		}
	}
	return st
}

func (b *boundary) next(t *testing.T, cmd Command) {
	t.Helper()
	if err := b.Resume(b.Stopped().ID, cmd, 0, Position{}); err != nil {
		t.Fatal(err)
	}
}

func (b *boundary) finish(t *testing.T, score int, code string) {
	t.Helper()
	st := b.Stopped()
	if b.abort {
		score = b.score
		b.Cancel()
		if b.done != 0 || b.fault != nil {
			t.Fatal("cancelled execution returned")
		}
	} else {
		b.next(t, Continue)
		b.run()
		if b.done != 1 || code == "" && b.fault != nil || code != "" && (b.fault == nil || b.fault.Code != code) {
			t.Fatalf("returned %d, fault %v, unexpected stop %+v", b.done, b.fault, b.Stopped())
		}
	}
	if b.score != score || b.calls != b.depth || b.Stopped() != nil || b.m.Busy() || b.m.Probe != nil || b.Resume(st.ID, Continue, 0, Position{}) == nil {
		t.Fatal("continuation escaped", b.done, b.score, b.calls, b.Stopped())
	}
	t.Log("score", b.score, "returned", b.done, "host entries", b.calls, "fault", b.fault)
}

func TestBoundarySource(t *testing.T) {
	atBoundary(t, func(t *testing.T, callback, abort bool) {
		const line = "\tx := 1 /* кот e\u0301 🌊 */; x = x+1"
		src := "func Body() {\r\n" + line + "\r\n\t// skip\r\n\r\n{\r\n x := 42\r\n testhost.Mark(x)\r\n}\r\ntesthost.Mark(x)\r\n}\r\nfunc Other(){testhost.Mark(7)}"
		b := harness(t, callback, abort, src, 200)
		file := b.entry.File
		for _, line := range []int{5, 6, 12} {
			b.Toggle(Position{file, line, 0})
			if p := b.Points[len(b.Points)-1]; p.Bound || p.Line != line || p.Moved {
				t.Fatal("crossed a source boundary", p)
			}
		}
		second := utf8.RuneCountInString(line[:strings.Index(line, "x =")]) + 1
		for _, col := range []int{2, second} {
			b.Toggle(Position{file, 4, col})
		}
		b.Toggle(Position{file, 9, 0})
		b.Toggle(Position{file, 11, 0})
		for i, l := range []int{4, 4, 9, 11} {
			st := b.check(t, l, "breakpoint")
			f := st.Stack[0]
			if i < 2 {
				p := f.Point
				text := header + src
				want := []string{"x := 1", "x = x+1"}[i]
				if p.Column != []int{2, second}[i] || p.EndColumn != p.Column+len(want) || p.EndLine != l || text[p.Start:p.End] != want {
					t.Fatal("wrong source range", p, text[p.Start:p.End])
				}
			}
			x, err := b.Watch(st.ID, 0, "x")
			if i == 0 {
				if err == nil || len(f.Variables) != 0 {
					t.Fatal("binding visible before initialization", x, f.Variables)
				}
			} else if err != nil || x != []string{"", "1", "42", "2"}[i] || len(f.Variables) != 1 || f.Variables[0].Type != "int" || f.Variables[0].Text != x {
				t.Fatal("wrong scope", i, x, err, f.Variables)
			}
			if i < 3 {
				b.next(t, Continue)
			}
		}
		if b.score != 42 {
			t.Fatal("repeated side effect", b.score)
		}
		b.finish(t, 422, "")
	})
}

func TestBoundarySteps(t *testing.T) {
	atBoundary(t, func(t *testing.T, callback, abort bool) {
		b := harness(t, callback, abort, `func Body(){
 x:=B(3)
 testhost.Mark(x)
}
func B(n int) int{
 k:=C(n)
 return k+1
}
func C(n int) int{
 return n+2
}`, 200)
		b.Toggle(Position{b.entry.File, 4, 0})
		id := b.check(t, 4, "breakpoint").Stack[0].Call
		for i, cmd := range []Command{Into, Into, Out, Over} {
			b.next(t, cmd)
			st := b.check(t, []int{8, 12, 9, 5}[i], "step")
			depth := []int{2, 3, 2, 1}[i]
			if len(st.Stack) != depth+b.depth || st.Stack[depth-1].Call != id || id == 0 {
				t.Fatal("invalid caller", st.Stack)
			}
			for j, name := range []string{"Body", "B", "C"}[:depth] {
				if st.Stack[depth-1-j].Function != name {
					t.Fatal("wrong stack", st.Stack)
				}
			}
			v, err := b.Watch(st.ID, 0, []string{"n", "n", "k", "x"}[i])
			if err != nil || v != []string{"3", "3", "5", "6"}[i] {
				t.Fatal(i, v, err)
			}
		}
		b.finish(t, 6, "")
	})
}

func TestBoundaryRepeat(t *testing.T) {
	atBoundary(t, func(t *testing.T, callback, abort bool) {
		b := harness(t, callback, abort, `func Body(){
 for i:=0;i<3;i++{
    Sum(i)
 }
 testhost.Mark(9)
}
func Sum(n int){
 testhost.Mark(n)
 if n>0 {Sum(n-1)}
}`, 300)
		for _, l := range []int{5, 7, 10} {
			b.Toggle(Position{b.entry.File, l, 0})
		}
		ids := map[uint64]bool{}
		for i, line := range []int{5, 10, 5, 10, 10, 5, 10, 10, 10, 7} {
			st := b.check(t, line, "breakpoint")
			if line == 10 {
				id := st.Stack[0].Call
				if id == 0 || ids[id] {
					t.Fatal("reused invocation", id)
				}
				ids[id] = true
			}
			if i != 9 {
				b.next(t, Continue)
			}
		}
		if b.Points[0].Hits != 3 || b.Points[2].Hits != 6 || b.score != 10210 {
			t.Fatal(b.Points, b.score)
		}
		b.finish(t, 102109, "")
	})
}

func TestBoundaryHost(t *testing.T) {
	atBoundary(t, func(t *testing.T, callback, abort bool) {
		b := harness(t, callback, abort, nestedHostSource, 100)
		b.Toggle(Position{b.entry.File, 4, 0})
		body := b.check(t, 4, "breakpoint").Stack[0]
		if body.Host != "Mark" || b.score != 0 {
			t.Fatal("missing host at entry", body)
		}
		b.next(t, Into)
		st := b.check(t, 5, "step")
		if len(st.Stack) != 1+b.depth || st.Stack[0].Host != "Nested" || b.score != 1 {
			t.Fatal("extra Go frame", st.Stack)
		}
		b.next(t, Into)
		st = b.check(t, 9, "step")
		if len(st.Stack) != 2+b.depth || st.Stack[1].Host != "Nested" || st.Stack[1].Call != body.Call || st.Stack[0].Function != "Child" {
			t.Fatal(st.Stack)
		}
		if b.abort {
			hostObservation(t, "debug", callback, "suspend", "waiting in Child after Mark 1")
		} else {
			hostObservation(t, "debug", callback, "nested", "Child entered through Nested")
		}
		b.next(t, Out)
		st = b.check(t, 6, "step")
		if len(st.Stack) != 1+b.depth || st.Stack[0].Call != body.Call || b.score != 12 {
			t.Fatal(st.Stack, b.score)
		}
		b.finish(t, 123, "")
		hostResult(t, b, "debug", callback, abort)
	})
}

func TestBoundaryBudget(t *testing.T) {
	atBoundary(t, func(t *testing.T, callback, abort bool) {
		const limit = 180
		b := harness(t, callback, abort, `func Body(){
 n:=0
 for n>=0{
    n++
 }
}`, limit)
		b.BreakOnFault = true
		b.Toggle(Position{b.entry.File, 6, 0})
		left := uint64(limit)
		count := 0
		for {
			b.run()
			st := b.Stopped()
			if st == nil || st.Remaining >= left || b.fault != nil || count > limit {
				t.Fatal("invalid budget", count, st, b.fault)
			}
			left = st.Remaining
			for range 4 {
				b.run()
			}
			if b.m.Remaining() != left || b.Stopped() != st {
				t.Fatal("budget changed on pause")
			}
			if st.Reason == "fault" {
				if left != 0 || count < 10 || !strings.Contains(st.Detail, vm.CodeBudget) {
					t.Fatal(count, st)
				}
				break
			}
			count++
			b.next(t, Continue)
		}
		b.finish(t, 0, vm.CodeBudget)
		stats := b.m.Stats()
		if stats.BudgetAborts != 1 || stats.Faults != 1 || !abort && stats.Instructions != limit {
			t.Fatal(stats)
		}
	})
}

func TestBoundaryFault(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before int
	}{{"before", 0}, {"after", 1}} {
		t.Run(tc.name, func(t *testing.T) {
			atBoundary(t, func(t *testing.T, callback, abort bool) {
				mark := ""
				if tc.before == 1 {
					mark = "testhost.Mark(1)"
				}
				b := harness(t, callback, abort, "func Body(){\n n:=0\n "+mark+"\n x:=9/n\n testhost.Mark(x)\n}", 100)
				b.BreakOnFault = true
				st := b.check(t, 6, "fault")
				if !strings.Contains(st.Detail, vm.CodeDivZero) || b.score != tc.before || len(st.Stack) != 1+b.depth {
					t.Fatal(st, b.score)
				}
				b.finish(t, tc.before, vm.CodeDivZero)
				if !abort && (b.fault.Stack[0].Function != "Body" || b.m.Stats().Faults != 1) {
					t.Fatal("lost fault origin", b.fault)
				}
			})
		})
	}
}
