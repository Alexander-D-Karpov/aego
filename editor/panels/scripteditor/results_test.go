package scripteditor

import (
	"fmt"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func TestResultKeys(t *testing.T) {
	h, ed, caller, _, _ := codeCloseFixture(t)
	h.d.Now = func() float64 { return 0 }
	const file = "scripts/scores_test.aes"
	if err := document.WriteAtomic(ed.Docs.Abs(file), []byte("first\nsecond\nthird\n")); err != nil {
		t.Fatal(err)
	}
	doc, err := ed.Docs.OpenScript(file)
	if err != nil {
		t.Fatal(err)
	}
	p := h.show(doc)
	p.tests.hash = p.documentHash()
	run := context.TestRun{Request: context.TestRequest{File: file, Seed: 1<<63 + 17, Variant: "local"}}
	for i := range 47 {
		run.Cases = append(run.Cases, context.TestCase{Name: fmt.Sprintf("game.Test%02d", i), File: file, Line: 2})
	}
	last := &run.Cases[46]
	last.Failure = "missing reward"
	for range 32 {
		last.Stack = append(last.Stack, context.TestFrame{Function: "game.Grant", File: caller.Path, Line: 1, Column: 2})
	}
	last.Stack[31].Column = 6
	h.d.Tests = &run
	var requests []context.TestRequest
	h.d.RunTests = func(r context.TestRequest) error { requests = append(requests, r); return nil }
	if err := ed.Commands.Register(h.resultsCommand()); err != nil {
		t.Fatal(err)
	}
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Light()
	in := new(input.State)
	frame := func() {
		ui.Begin(in, mathx.Vec2{X: 280, Y: 160}, 1)
		p.testHeader(ui, mathx.Rect{W: 140, H: 26}, 130)
		ui.End()
		in.BeginFrame()
	}
	show := func() {
		t.Helper()
		h.active = h.show(doc)
		if err := ed.Commands.Run(CommandTestResults); err != nil {
			t.Fatal(err)
		}
		frame()
		frame()
		if !ui.AnyPopup() {
			t.Fatal("results missing in split")
		}
	}
	key := func(scan input.Scancode, mods input.Mods) {
		in.ApplyKeyDown(scan, 0, mods, false)
		frame()
		in.ApplyKeyUp(scan, 0, 0)
		frame()
	}
	show()
	key(input.KeyEnd, 0)
	if p.tests.scroll <= 0 {
		t.Fatal("did not scroll")
	}
	key(input.KeyTab, 0)
	key(input.KeyEnd, 0)
	if p.tests.expanded != 47 || p.tests.frame != 31 || p.tests.stackScroll == 0 {
		t.Fatal(p.tests.testPicker)
	}
	key(input.KeyEnter, 0)
	drainCodeClose(t, h)
	if h.active.doc != caller || caller.Code.Cursor() != 5 || ui.AnyPopup() {
		t.Fatal("wrong frame")
	}
	show()
	in.ApplyText([]byte("ReWaRd"))
	frame()
	key(input.KeyEnter, input.PrimaryMod())
	want := run.Request
	want.Case = last.Name
	if len(requests) != 1 || requests[0] != want || ui.AnyPopup() {
		t.Fatal(requests)
	}
	run.Error = "Compilation failed"
	for i := range 99 {
		run.Diagnostics = append(run.Diagnostics, context.ScriptProblem{Path: file, Code: "AES4001", Message: fmt.Sprintf("item %d", i), Line: 1, Col: 1, Error: i%2 == 0})
	}
	run.Diagnostics[98].Line, run.Diagnostics[98].Col = 3, 2
	show()
	in.ApplyText([]byte("item 98"))
	frame()
	key(input.KeyEnter, 0)
	drainCodeClose(t, h)
	if h.active.doc != doc || doc.Code.Cursor() != doc.Code.LineStart(2)+1 || ui.AnyPopup() {
		t.Fatal("unreachable diagnostic", doc.Code.Cursor())
	}
	show()
	run.Running = true
	frame()
	if ui.AnyPopup() || ed.Commands.Enabled(CommandTestResults) {
		t.Fatal("results from previous run are active")
	}
}
