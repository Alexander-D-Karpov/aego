package scripteditor

import (
	"fmt"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/ui/core"
)

func TestStackSearchAndResume(t *testing.T) {
	ui := core.New(text.NewFont(14, 1, 18, 14))
	in := new(input.State)
	s := new(debugger.Session)
	h := &Host{debug: debugView{session: s}}
	p := &Panel{host: h, fid: core.IDOf("frames")}
	st := &debugger.Stop{ID: 42, Stack: make([]debugger.Frame, 96)}
	for i := range st.Stack {
		st.Stack[i].File = "scripts/player.aes"
		st.Stack[i].Function = fmt.Sprintf("walk%02d", i)
		st.Stack[i].Line = i + 1
	}
	p.debug.stopID = st.ID
	frame := func() {
		ui.Begin(in, mathx.Vec2{X: 280, Y: 160}, 1)
		p.callStack(ui, mathx.Rect{X: 50, Y: 3, W: 200, H: 22}, s, st, "breakpoint")
		ui.End()
		in.BeginFrame()
	}
	open := func() {
		pos := mathx.Vec2{X: 100, Y: 12}
		in.ApplyMouseMove(pos, mathx.Vec2{})
		in.ApplyMouseDown(pos, input.MouseLeft)
		frame()
		in.ApplyMouseUp(pos, input.MouseLeft)
		frame()
		frame()
	}
	open()
	in.ApplyKeyDown(input.KeyEnd, 0, 0, false)
	frame()
	if h.debug.inspection.stack.selected != 95 || h.debug.inspection.stack.scroll <= 0 {
		t.Fatal("hidden caller")
	}
	in.ApplyKeyUp(input.KeyEnd, 0, 0)
	in.ApplyText([]byte("Walk7"))
	frame()
	d := &h.debug.inspection.stack
	if len(d.matches) != 10 || d.matches[0] != 70 || d.scroll != 0 {
		t.Fatal(d.matches, d.scroll)
	}
	in.ApplyKeyDown(input.KeyEnter, 0, 0, false)
	frame()
	if len(h.queue) != 1 || ui.AnyPopup() {
		t.Fatal("missing caller navigation")
	}
	h.queue[0]()
	if s.Selected != 0 || len(h.queue) != 1 {
		t.Fatal("navigated after stop ended")
	}
	in = new(input.State)
	s.Selected = 70
	p = &Panel{host: h, fid: core.IDOf("caller")}
	p.debug.stopID = st.ID
	open()
	d = &h.debug.inspection.stack
	if d.query != "Walk7" || len(d.matches) != 10 || d.matches[d.selected] != s.Selected {
		t.Fatalf("lost search on changing tabs, query %q, count %d, selected %d", d.query, len(d.matches), d.selected)
	}
	in.ApplyText([]byte("walk40"))
	frame()
	if d.query != "walk40" || len(d.matches) != 1 || d.matches[0] != 40 {
		t.Fatal("typing did not replace the previous search", d.query)
	}
	v := h.debug.atStop(st.ID).variables(0)
	v.query, v.scroll = "points", 150
	if other := h.debug.atStop(st.ID).variables(70); other.query != "" || other.scroll != 0 {
		t.Fatal("callers share a locals filter")
	}
	if got := h.debug.atStop(st.ID).variables(0); got.query != "points" || got.scroll != 150 {
		t.Fatal("lost locals position on return")
	}
	p.closeInspection(ui)
	h.followStop()
	if ui.AnyPopup() || h.debug.inspection.locals != nil || len(d.labels) != 0 || d.query != "" || p.debug.stopID != 0 {
		t.Fatal("expired stack retained")
	}
}
