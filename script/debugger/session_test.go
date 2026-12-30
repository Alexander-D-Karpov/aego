//go:build !aego_runtime && !aego_playground && !aego_try

package debugger

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

func fixture(t *testing.T, src string, budget uint64) (*Session, *vm.Machine, *vm.Module) {
	m, mod := program(t, src, budget)
	s := new(Session)
	s.Bind(1, []*bytecode.Module{mod.Source()})
	return s, m, mod
}

func stopped(t *testing.T, s *Session, line int, reason string) *Stop {
	t.Helper()
	st := s.Stopped()
	if st == nil || st.Stack[0].Line != line || st.Reason != reason {
		t.Fatalf("want %s on line %d, got %+v", reason, line, st)
	}
	return st
}

func TestNestedStepsAndWatch(t *testing.T) {
	s, m, mod := fixture(t, `func A() int {
	x := B(3)
	return x+1
}
func B(n int) int {
	k := C(n)
	return k+1
}
func C(n int) int {
	return n+2
}
`, 100)
	defer s.Cancel()
	file := mod.Func("A").File
	s.Toggle(Position{file, 3, 0})
	s.Toggle(Position{file, 5, 0})
	if !s.Points[0].Bound || s.Points[1].Bound {
		t.Fatal(s.Points)
	}
	var result int64
	run := func() {
		v, fl := m.Call(mod.Func("A"), nil, nil)
		if fl == nil {
			result = v[0].Int()
		}
	}
	s.Drive(m, run)
	st := stopped(t, s, 3, "breakpoint")
	for i, cmd := range []Command{Into, Into, Out, Over, Continue} {
		left := m.Remaining()
		s.Drive(m, run)
		if left != m.Remaining() {
			t.Fatal("waiting used instruction budget")
		}
		if err := s.Resume(st.ID, cmd, 0, Position{}); err != nil {
			t.Fatal(err)
		}
		if s.Resume(st.ID, cmd, 0, Position{}) == nil {
			t.Fatal("duplicate command accepted")
		}
		if _, err := s.Watch(st.ID, 0, "n"); err == nil {
			t.Fatal("read after continue")
		}
		s.Drive(m, run)
		if i == 4 {
			break
		}
		st = stopped(t, s, []int{7, 11, 8, 4}[i], "step")
		if i == 1 {
			if len(st.Stack) != 3 {
				t.Fatal(st)
			}
			if v, err := s.Watch(st.ID, 1, "n * 2 == 6 && n > 0"); err != nil || v != "true" {
				t.Fatal(v, err)
			}
			for _, bad := range []string{"true || C(4)", "C(4)", "n = 7", "n + true", "n / 0", "n<<30000", "k"} {
				if _, err := s.Watch(st.ID, 1, bad); err == nil {
					t.Fatal("accepted", bad)
				}
			}
		}
	}
	if s.Stopped() != nil || result != 7 {
		t.Fatal(result, s.Stopped())
	}
}

func TestUnicodeBreakpointsAndShadow(t *testing.T) {
	line := "  x := 1 /* кот */; x = x+1"
	s, m, mod := fixture(t, "func A() int {\n"+line+"\n {\n x := 42\n x = x+1\n }\n return x\n}\n", 100)
	defer s.Cancel()
	file := mod.Func("A").File
	for _, col := range []int{3, utf8.RuneCountInString(line[:strings.Index(line, "x =")]) + 1} {
		s.Toggle(Position{file, 3, col})
	}
	s.Toggle(Position{file, 6, 0})
	s.Toggle(Position{file, 8, 0})
	run := func() { m.Call(mod.Func("A"), nil, nil) }
	for i, line := range []int{3, 3, 6, 8} {
		s.Drive(m, run)
		st := stopped(t, s, line, "breakpoint")
		v, err := s.Watch(st.ID, 0, "x")
		if i == 2 {
			if vars := st.Stack[0].Variables; len(vars) != 1 || vars[0].Name != "x" || vars[0].Text != v {
				t.Fatalf("Watch %q and locals %+v disagree", v, vars)
			}
		}
		if (i == 0) != (err != nil) || v != []string{"", "1", "42", "2"}[i] {
			t.Fatal(i, v, err)
		}
		if err := s.Resume(st.ID, Continue, 0, Position{}); err != nil {
			t.Fatal(err)
		}
	}
	s.Drive(m, run)
	if s.Stopped() != nil {
		t.Fatal("repeated stop")
	}
}

func TestConditionAndBudget(t *testing.T) {
	s, m, mod := fixture(t, `func Spin() {
	n := 0
	for n >= 0 {
		n++
	}
}
`, 150)
	defer s.Cancel()
	s.BreakOnFault = true
	file := mod.Func("Spin").File
	s.Toggle(Position{file, 4, 0})
	s.Toggle(Position{file, 5, 0})
	s.Points[0].Every = 2
	s.Points[0].Condition = "n < 5"
	s.Points[1].Log = "n={n}"
	var fault *vm.Fault
	run := func() { _, fault = m.Call(mod.Func("Spin"), nil, nil) }
	for _, want := range []string{"1", "3"} {
		s.Drive(m, run)
		st := stopped(t, s, 4, "breakpoint")
		if got, err := s.Watch(st.ID, 0, "n"); err != nil || got != want {
			t.Fatal(got, err)
		}
		if err := s.Resume(st.ID, Continue, 0, Position{}); err != nil {
			t.Fatal(err)
		}
	}
	s.Drive(m, run)
	st := s.Stopped()
	if st == nil || st.Reason != "fault" || st.Remaining != 0 || fault != nil || len(s.Log) < 5 || s.Log[4] != "n=4" {
		t.Fatal(st, s.Log, fault)
	}
	if err := s.Resume(st.ID, Continue, 0, Position{}); err != nil {
		t.Fatal(err)
	}
	s.Drive(m, run)
	if fault == nil || fault.Code != vm.CodeBudget || m.Stats().Instructions != 150 {
		t.Fatal(fault, m.Stats())
	}
}

func TestRebindSuspendedProgram(t *testing.T) {
	const src = "func F() int {\n x := 2\n return x\n}\n"
	for _, pending := range []bool{false, true} {
		s, m, mod := fixture(t, src, 100)
		defer s.Cancel()
		pos := Position{mod.Func("F").File, 4, 0}
		s.Toggle(pos)
		completed := false
		s.Drive(m, func() {
			m.Call(mod.Func("F"), nil, nil)
			completed = true
		})
		st := stopped(t, s, 4, "breakpoint")
		if !s.CanRunTo(pos, st.Stack[0].SourceHash) || s.CanRunTo(pos, [32]byte{}) {
			t.Fatal("cursor must match the loaded source")
		}
		if pending {
			if err := s.Resume(st.ID, ToCursor, 0, pos); err != nil {
				t.Fatal(err)
			}
		}
		next, updated := program(t, src, 100)
		s.Bind(2, []*bytecode.Module{updated.Source()})
		if s.Waiting() || s.Stopped() != nil || s.machine != nil || m.Probe != nil || completed || s.target.File != "" {
			t.Fatal("suspended program retained or continued", pending)
		}
		s.Drive(next, func() { next.Call(updated.Func("F"), nil, nil) })
		nextStop := stopped(t, s, 4, "breakpoint")
		if nextStop.Generation != 2 || nextStop.ID == st.ID {
			t.Fatal(nextStop)
		}
		if _, err := s.Watch(st.ID, 0, "x"); err == nil {
			t.Fatal("previous observation still valid")
		}
		if err := s.Resume(st.ID, Continue, 0, Position{}); err == nil {
			t.Fatal("previous continue accepted")
		}
		s.Cancel()
	}
}

func TestReloadMovesOnlyUnambiguousStatements(t *testing.T) {
	const src = "func F() int {\n x := 0\n x++\n return x\n}\n"
	s, _, mod := fixture(t, src, 100)
	file := mod.Func("F").File
	s.Toggle(Position{file, 4, 0})
	b := s.Points[0]
	b.Condition = "x==0"
	if err := s.Configure(0, b); err != nil {
		t.Fatal(err)
	}
	bind := func(src string) {
		_, mod := program(t, src, 100)
		s.Bind(s.Generation+1, []*bytecode.Module{mod.Source()})
	}
	bind(strings.Replace(src, " x++", " x += 2\n x++", 1))
	if p := s.Points[0]; !p.Moved || !p.Bound || p.Line != 5 || p.Condition != "x==0" {
		t.Fatal(p)
	}
	bind(strings.Replace(src, " x++", " x++\n x++", 1))
	if s.Points[0].Bound {
		t.Fatal("ambiguous statement moved silently")
	}
	bind(strings.Replace(src, " F(", " Other(", 1))
	if s.Points[0].Bound {
		t.Fatal("moved to a different method")
	}
	bind(src)
	if !s.Points[0].Bound || s.Points[0].Line != 4 {
		t.Fatal(s.Points)
	}
	s.Rename(file, "scripts/game/new.aes")
	if s.Points[0].Bound {
		t.Fatal("old path still bound")
	}
	s.Rename("scripts/game/new.aes", file)
	if !s.Points[0].Bound {
		t.Fatal("renamed source lost breakpoint")
	}
}

func TestCancelFromRunningOwner(t *testing.T) {
	s, m, _ := fixture(t, "func F() {}\n", 50)
	s.BreakOnFault = true
	s.Drive(m, s.Cancel)
	if m.Probe != nil || s.Stopped() != nil {
		t.Fatal("owner leaked")
	}
}

func TestBoundedSliceWatch(t *testing.T) {
	s, m, mod := fixture(t, `func A() int {
	a := []int{1,2}
	for i := 2; i < 100000; i++ { a = append(a,i) }
	return a[99999]
}
`, 3000000)
	defer s.Cancel()
	s.Toggle(Position{mod.Func("A").File, 5, 0})
	s.Drive(m, func() { m.Call(mod.Func("A"), nil, nil) })
	st := stopped(t, s, 5, "breakpoint")
	var samples [101]time.Duration
	for i := range samples {
		start := time.Now()
		stack, err := s.Stack()
		if err != nil || len(stack.Frames) == 0 || len(st.Stack[0].Variables) == 0 {
			t.Fatal(err, stack)
		}
		page, err := s.Children(st.ID, 0, "a", 0, 64)
		samples[i] = time.Since(start)
		if err != nil || len(page) != 64 || page[63].Text != "63" {
			t.Fatal(err, page)
		}
	}
	first := samples[0]
	slices.Sort(samples[:])
	t.Logf("stack and locals: 100000 elements, page=64 first=%v median=%v p95=%v", first, samples[50], samples[95])
	if samples[95] > 100*time.Millisecond {
		t.Errorf("opening the first page took %v p95", samples[95])
	}
	if got, err := s.Watch(st.ID, 0, "a[99998+1]"); err != nil || got != "99999" {
		t.Fatal(got, err, st)
	}
	for _, bad := range []string{"a[-1]", "a[100000]", "a[true]", "a[unknown]", "a[0]=1", "a[func()]"} {
		if _, err := s.Watch(st.ID, 0, bad); err == nil {
			t.Error("accepted", bad)
		}
	}
	items, err := s.Children(st.ID, 0, "a", 99990, 64)
	if err != nil || len(items) != 10 || items[9].Text != "99999" {
		t.Fatal(items, err)
	}
	s.Generation++
	if _, err := s.Children(st.ID, 0, "a", 0, 1); err == nil {
		t.Fatal("wrong generation could inspect data")
	}
	if _, err := s.Source(st.ID, 0); err == nil {
		t.Fatal("wrong generation could inspect source")
	}
	s.Generation--
	if _, err := s.Children(st.ID, 0, "a", 0, 65); err == nil {
		t.Fatal("unbounded page")
	}
	if err := s.Resume(st.ID, Continue, 0, Position{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Children(st.ID, 0, "a", 0, 1); err == nil {
		t.Fatal("stale inspection")
	}
	s.Drive(m, func() { t.Error("ran a fresh frame") })
	if s.machine != nil {
		t.Fatal("retained VM")
	}
}

func TestCursorInterruptionAndRecursion(t *testing.T) {
	s, m, mod := fixture(t, `func A(n int) int {
	if n <= 0 {return 0}
	n = A(n-1)
	return n+1
}
`, 100)
	defer s.Cancel()
	pos := func(line int) Position { return Position{mod.Func("A").File, line, 0} }
	s.Toggle(pos(4))
	run := func() { m.Call(mod.Func("A"), nil, []vm.Value{vm.Int(2)}) }
	s.Drive(m, run)
	st := stopped(t, s, 4, "breakpoint")
	root := st.Stack[0].Call
	if root == 0 {
		t.Fatal("missing root identity")
	}
	if err := s.Resume(st.ID, ToCursor, 0, pos(5)); err != nil {
		t.Fatal(err)
	}
	s.Drive(m, run)
	st = stopped(t, s, 4, "breakpoint")
	if st.Stack[0].Call == root || st.Stack[1].Call != root || s.target != (Position{}) {
		t.Fatal("wrong recursive frame or stale cursor")
	}
	if err := s.Resume(st.ID, ToCursor, 0, pos(5)); err != nil {
		t.Fatal(err)
	}
	s.Drive(m, run)
	st = stopped(t, s, 5, "cursor")
	if err := s.Resume(st.ID, ToCursor, 0, pos(5)); err != nil {
		t.Fatal(err)
	}
	s.CancelStep()
	s.Drive(m, run)
	if s.Stopped() != nil || s.Points[0].Hits != 2 || s.target != (Position{}) {
		t.Fatal(s.Stopped(), s.Points)
	}
}

func TestStepOutOfRootDoesNotEnterNextEvent(t *testing.T) {
	s, m, mod := fixture(t, "func First() int { return 1 }\nfunc Second() int { return 2 }\n", 100)
	defer s.Cancel()
	var ended []string
	s.OnStepEnd = func(reason string) { ended = append(ended, reason) }
	count := 0
	run := func() {
		for _, name := range []string{"First", "Second"} {
			v, fault := m.Call(mod.Func(name), nil, nil)
			if fault == nil {
				count += int(v[0].Int())
			}
		}
	}
	s.Pause()
	s.Drive(m, run)
	st := stopped(t, s, 2, "pause")
	if err := s.Resume(st.ID, Out, 0, Position{}); err != nil {
		t.Fatal(err)
	}
	s.Drive(m, run)
	if len(ended) != 1 || s.Active() || count != 3 {
		t.Fatal(ended, count, s.Stopped())
	}
}

func TestPointPageAndIdempotentPlacement(t *testing.T) {
	s, _, module := fixture(t, "func A() int {\n  x := 1; x = x + 1; return x\n}\n", 100)
	file := module.Func("A").File
	page, err := s.Statements(file, 0)
	if err != nil || len(page.Statements) < 2 {
		t.Fatal(err, page)
	}
	for _, pt := range page.Statements[:2] {
		p := Position{pt.File, pt.Line, pt.Column}
		if _, err := s.Put(Breakpoint{Position: p}); err != nil {
			t.Fatal(err)
		}
	}
	first := page.Statements[0]
	line := Position{file, first.Line, 0}
	p, err := s.Put(Breakpoint{Position: line, Condition: "true"})
	if err != nil || p.Column != first.Column || len(s.Points) != 2 || s.Points[0].Condition != "true" {
		t.Fatal(p, err, s.Points)
	}
	if s.ClearAt(line) == nil || len(s.Points) != 2 {
		t.Fatal("ambiguous deletion changed the line")
	}
	if s.ClearAt(p) != nil || s.ClearAt(line) != nil || len(s.Points) != 0 {
		t.Fatal("failed to remove points")
	}
}

func TestMoveBreakpointBindsNewStatement(t *testing.T) {
	s, m, mod := fixture(t, "func A() int {\n x := 41\n x = x+1\n return x\n}\n", 100)
	defer s.Cancel()
	file := mod.Func("A").File
	from, to := Position{File: file, Line: 3}, Position{File: file, Line: 4}
	s.Toggle(from)
	s.Toggle(to)
	original := s.Points[0]
	if err := s.MovePoint(from, 4); err == nil || len(s.Points) != 2 || s.Points[0] != original {
		t.Fatal(err, s.Points)
	}
	s.Toggle(to)
	s.Points[0].Condition = "x == 41"
	s.Points[0].Hits = 7
	if err := s.MovePoint(from, 4); err != nil {
		t.Fatal(err)
	}
	b := s.Points[0]
	if b.Position != to || !b.Moved || !b.Bound || b.Hits != 0 || b.Anchor == original.Anchor || b.Condition != "x == 41" {
		t.Fatal(b)
	}
	s.Drive(m, func() { m.Call(mod.Func("A"), nil, nil) })
	stopped(t, s, 4, "breakpoint")
}

func TestFaultFilter(t *testing.T) {
	s, m, mod := fixture(t, "func F(n int) int { return 12/n }\n", 100)
	defer s.Cancel()
	var fault *vm.Fault
	run := func() { _, fault = m.Call(mod.Func("F"), nil, []vm.Value{vm.Int(0)}) }
	q := Filter{Kind: "fault", Name: vm.CodeBudget}
	if err := s.SetFilter(q); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Filter{{Kind: "signal"}, {Kind: "unknown", Name: "F"}, {Kind: "function", Name: "F", Node: "1"}} {
		if s.SetFilter(bad) == nil || s.Filter() != q {
			t.Fatal("invalid filter changed active selection", bad)
		}
	}
	s.Drive(m, run)
	if s.Waiting() || fault == nil || fault.Code != vm.CodeDivZero {
		t.Fatal(fault, s.Stopped())
	}
	fault = nil
	q.Name = vm.CodeDivZero
	if err := s.SetFilter(q); err != nil {
		t.Fatal(err)
	}
	s.Drive(m, run)
	st := stopped(t, s, 2, "fault")
	if fault != nil || !strings.Contains(st.Detail, q.Name) {
		t.Fatal(fault, st)
	}
	if err := s.Resume(st.ID, Continue, 0, Position{}); err != nil {
		t.Fatal(err)
	}
	s.Drive(m, run)
	if fault == nil || fault.Code != vm.CodeDivZero || m.Stats().Faults != 2 {
		t.Fatal(fault, m.Stats())
	}
}
