//go:build !aego_runtime && !aego_playground && !aego_try

package debugger

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

func TestProjectIndexCannotArmRuntime(t *testing.T) {
	s, m, mod := fixture(t, "func A() int {\n x:=2\n return x\n}\n", 100)
	s.Toggle(Position{mod.Func("A").File, 3, 0})
	modules := []*bytecode.Module{mod.Source()}
	run := func() { m.Call(mod.Func("A"), nil, nil) }
	s.Drive(m, run)
	first := stopped(t, s, 3, "breakpoint")
	s.Index(1, modules)
	s.Pause()
	s.BreakOnFault = true
	if s.Loaded() || s.Active() || !s.HasSymbols() || !s.Points[0].Bound || s.Points[0].Hits != 0 || len(s.bound) != 0 || m.Busy() || s.machine != nil || m.Probe != nil {
		t.Fatal("project index holds the runtime")
	}
	if err := s.Resume(first.ID, Continue, 0, Position{}); err == nil {
		t.Fatal("old stop accepted")
	}
	s.Bind(1, modules)
	s.Drive(m, run)
	if st := stopped(t, s, 3, "breakpoint"); st.ID <= first.ID {
		t.Fatal(st)
	}
	s.Cancel()
}

func TestBreakpointInDraft(t *testing.T) {
	s, _, old := fixture(t, "func A() int {\n x:=2\n return x\n}\n", 100)
	const text = "func A() int {\n x:=2\n return x+1\n}\n"
	m, updated := program(t, text, 100)
	source := updated.Source().Functions[0].Symbols.SourceHash()
	file := old.Func("A").File
	from := Position{file, 3, 0}
	s.Toggle(from)
	if err := s.MovePointSource(from, 4, source); err != nil {
		t.Fatal(err)
	}
	if b := s.Points[0]; b.Bound || !b.AwaitingSource || b.Anchor != [32]byte{} {
		t.Fatal("bound draft to a different command", b)
	}
	points := append([]Breakpoint(nil), s.Points...)
	s.SetPoints(points)
	s.Bind(2, []*bytecode.Module{updated.Source()})
	if b := s.Points[0]; !b.Bound || b.AwaitingSource || b.Anchor == [32]byte{} {
		t.Fatal("did not bind to draft", b)
	}
	s.Drive(m, func() { m.Call(updated.Func("A"), nil, nil) })
	stopped(t, s, 4, "breakpoint")
	s.Cancel()
	_, shifted := program(t, "\n"+text, 100)
	s.Bind(3, []*bytecode.Module{shifted.Source()})
	if b := s.Points[0]; !b.Bound || b.Line != 5 || !b.Moved {
		t.Fatal("lost verified statement", b)
	}
}

func TestNestedInspection(t *testing.T) {
	s, m, mod := fixture(t, `type Point struct {
 X int
 Y int
}
func A() int {
 var points []Point
 points = append(points,Point{X:1,Y:2})
 points = append(points,Point{X:3,Y:4})
 return points[1].Y
}
`, 10000)
	defer s.Cancel()
	pos := Position{mod.Func("A").File, 10, 0}
	if _, err := s.Put(Breakpoint{Position: pos, Condition: "points[0].Y < points[1].Y"}); err != nil {
		t.Fatal(err)
	}
	s.Drive(m, func() { m.Call(mod.Func("A"), nil, nil) })
	st := stopped(t, s, 10, "breakpoint")
	got, err := s.Watch(st.ID, 0, "points[points[0].X].Y + points[0].Y")
	if err != nil || got != "6" {
		t.Fatal(got, err, st.Stack[0].Variables)
	}
	children, err := s.Children(st.ID, 0, "points[1]", 1, 1)
	if err != nil || len(children) != 1 || children[0].Name != "Y" || children[0].Text != "4" {
		t.Fatal(children, err)
	}
	for _, expr := range []string{"points[1].X()", "points[0].X[0]", "points[0].Z", "points[2].Y", "points[0][1]", "points[false].X", "points[0].Y" + strings.Repeat(".X", vm.MaxInspectDepth+2)} {
		if _, err := s.Watch(st.ID, 0, expr); err == nil {
			t.Error("accepted", expr)
		}
	}
	if err := s.Resume(st.ID, Continue, 0, Position{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Children(st.ID, 0, "points[0]", 0, 1); err == nil {
		t.Fatal("stale stop")
	}
	s.Drive(m, func() { t.Fatal("entered second frame") })
}

func TestAssetWatch(t *testing.T) {
	s, m, mod := fixture(t, "func A(target AssetRef<Texture>, empty AssetRef<Texture>, number int) int {\n return number\n}\n", 100)
	defer s.Cancel()
	pos := Position{File: mod.Func("A").File, Line: 3}
	s.Toggle(pos)
	value := vm.Value{A: 0x8000000000000001, B: 0xffeeeeeeffffffff}
	s.Drive(m, func() { m.Call(mod.Func("A"), nil, []vm.Value{value, {}, vm.Int(1)}) })
	st := stopped(t, s, 3, "breakpoint")
	target, ok := s.Asset(st.ID, 0, "target")
	if !ok || target != "8000000000000001ffeeeeeeffffffff" {
		t.Fatal(target, ok, st.Stack[0])
	}
	if got, err := s.Watch(st.ID, 0, "target"); err != nil || !strings.Contains(got, target) {
		t.Fatal(got, err)
	}
	if empty, ok := s.Asset(st.ID, 0, "empty"); !ok || empty != "" {
		t.Fatal(empty, ok)
	}
	for _, path := range []string{"number", "self.target", "target[0]", "target()"} {
		if _, ok := s.Asset(st.ID, 0, path); ok {
			t.Fatal(path)
		}
	}
	if _, ok := s.Asset(st.ID, 1, "target"); ok {
		t.Fatal("invalid frame")
	}
	if err := s.Resume(st.ID, Continue, 0, Position{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Asset(st.ID, 0, "target"); ok {
		t.Fatal("resumed frame")
	}
}

func TestReferenceWatch(t *testing.T) {
	s, m, mod := fixture(t, "func A(target NodeRef) int {\n return 3\n}\n", 100)
	defer s.Cancel()
	pos := Position{File: mod.Func("A").File, Line: 3}
	if _, err := s.Put(Breakpoint{Position: pos, Condition: "nil == target"}); err != nil {
		t.Fatal(err)
	}
	s.Drive(m, func() { m.Call(mod.Func("A"), nil, []vm.Value{{}}) })
	st := stopped(t, s, 3, "breakpoint")
	for expr, want := range map[string]string{"target": "nil", "target != nil": "false", "(nil)==target": "true"} {
		if got, err := s.Watch(st.ID, 0, expr); err != nil || got != want {
			t.Fatal(expr, got, err)
		}
	}
	if _, ok := s.Reference(st.ID, 0, "target"); ok {
		t.Fatal("nil reference exposed a node")
	}
	for _, expr := range []string{"target+1", "target == 0", "nil == 0", "target.Name", "target()", "target == nil && unknown != nil"} {
		if _, err := s.Watch(st.ID, 0, expr); err == nil {
			t.Error("accepted", expr)
		}
	}
}
