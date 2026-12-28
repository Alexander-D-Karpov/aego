package scripteditor

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/code"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func TestGutterMoveDisableReopen(t *testing.T) {
	previous := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(previous) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, mode := range []string{"input", "driver"} {
			t.Run(lang+"/"+mode, func(t *testing.T) {
				i18n.Default().SetLanguage(lang)
				checkBreakpointInput(t, lang, mode)
			})
		}
	}
}

func checkBreakpointInput(t *testing.T, lang, mode string) {
	pending, disabled := "Waiting for scripts", "Breakpoint disabled"
	if lang == i18n.Russian {
		pending, disabled = "Ожидание загрузки скриптов", "Точка останова отключена"
	}
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Light()
	in := new(input.State)
	s := new(debugger.Session)
	h := &Host{debug: debugView{session: s}, d: Deps{Commands: command.New()}}
	doc := &document.ScriptDocument{Path: "scripts/play.aes", Code: code.New([]byte("package game\nfunc Run(){\n x:=1\n x++\n}"))}
	p := &Panel{host: h, doc: doc, fid: core.IDOf("move")}
	for _, d := range h.debugCommands() {
		if err := h.d.Commands.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	frame := func() {
		ui.Begin(in, mathx.Vec2{X: 340, Y: 320}, 1)
		for line := 1; line <= doc.Code.Lines(); line++ {
			p.debugGutter(ui, mathx.Rect{X: 1, Y: float32(line) * 20, W: 14, H: 20}, line, false)
		}
		p.debugKeys(ui)
		ui.End()
		in.BeginFrame()
	}
	gesture := func(a, b float32, during func()) {
		from, to := mathx.Vec2{X: 7, Y: a*20 + 7}, mathx.Vec2{X: 7, Y: b*20 + 7}
		in.ApplyMouseMove(from, mathx.Vec2{})
		in.ApplyMouseDown(from, input.MouseLeft)
		frame()
		if during != nil {
			during()
		}
		in.ApplyMouseMove(to, mathx.Vec2{})
		frame()
		in.ApplyMouseUp(to, input.MouseLeft)
		frame()
		frame()
	}
	at := func(line int) debugger.Position { return debugger.Position{File: doc.Path, Line: line} }
	if mode == "driver" {
		h.active = p
		s.ToggleSource(at(3), p.documentHash())
	} else {
		gesture(3, 3, nil)
	}
	if h.active != p || len(s.Points) != 1 {
		t.Fatal(s.Points)
	}
	if got := breakpointLabel(s.Points[0], false); got != pending {
		t.Fatal(got)
	}
	s.Points[0].Condition = "x > 0"
	s.Points[0].Log = "value={x}"
	s.Points[0].Every = 7
	doc.Code.SetCursor(doc.Code.LineStart(2), false)
	if mode == "driver" {
		if err := h.d.Commands.Run(switchPoint); err != nil {
			t.Fatal(err)
		}
	} else {
		in.ApplyKeyDown(input.KeyF9, 0, input.ModShift, false)
		frame()
	}
	if len(s.Points) != 1 || !s.Points[0].Disabled {
		t.Fatal(s.Points)
	}
	if got := breakpointLabel(s.Points[0], false); got != disabled {
		t.Fatal(got)
	}
	in = new(input.State)
	if mode == "driver" {
		if err := s.MovePointSource(at(3), 4, p.documentHash()); err != nil {
			t.Fatal(err)
		}
	} else {
		gesture(3, 4, func() { s.Bind(2, nil) })
		if s.Points[0].Line != 3 {
			t.Fatal("stale move")
		}
		gesture(3, 4, nil)
	}
	if len(s.Points) != 1 || s.Points[0].Line != 4 || !s.Points[0].Moved || doc.Dirty() {
		t.Fatal(s.Points, doc.Dirty())
	}
	first, other := t.TempDir(), t.TempDir()
	local := state.Default()
	h.SaveDebug(local)
	if err := state.Save(first, local); err != nil {
		t.Fatal(err)
	}
	reload := func(root string) {
		st, err := state.Load(root)
		if err != nil {
			t.Fatal(err)
		}
		h.LoadDebug(st)
	}
	reload(other)
	if len(s.Points) != 0 {
		t.Fatal("leaked into another project")
	}
	reload(first)
	if len(s.Points) != 1 {
		t.Fatal(s.Points)
	}
	if v := s.Points[0]; !v.Disabled || v.Line != 4 || v.Condition != "x > 0" || v.Every != 7 || v.Log != "value={x}" {
		t.Fatal(v)
	}
	t.Log(lang, mode, pending, disabled, "3 -> 4, scoped restart with condition, log and count")
	if mode == "driver" {
		s.ToggleSource(at(4), p.documentHash())
	} else {
		gesture(4, 4, nil)
	}
	if len(s.Points) != 0 || doc.Dirty() {
		t.Fatal("did not remove point")
	}
}

func TestBreakpointSearchKeys(t *testing.T) {
	ui := core.New(text.NewFont(14, 1, 18, 14))
	in := new(input.State)
	s := new(debugger.Session)
	for i := range 96 {
		s.Points = append(s.Points, debugger.Breakpoint{Position: debugger.Position{File: "scripts/play.aes", Line: 96 - i}})
	}
	s.Points[43].Condition = "coins > 8"
	h := &Host{debug: debugView{session: s}, d: Deps{Commands: command.New()}}
	p := &Panel{host: h, doc: &document.ScriptDocument{Path: "scripts/play.aes", Code: code.New(nil)}, fid: core.IDOf("points")}
	h.active = p
	for _, d := range h.debugCommands() {
		if err := h.d.Commands.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	frame := func() {
		ui.Begin(in, mathx.Vec2{X: 280, Y: 160}, 2)
		p.debugHeader(ui, mathx.Rect{W: 230, H: 20}, 225)
		ui.End()
		in.BeginFrame()
	}
	key := func(k input.Scancode) {
		in.ApplyKeyDown(k, 0, 0, false)
		frame()
		in.ApplyKeyUp(k, 0, 0)
		frame()
	}
	id := core.IDSeq(p.fid, 820)
	open := func() {
		if err := h.d.Commands.Run("code.breakpoints"); err != nil {
			t.Fatal(err)
		}
		key(input.KeyEnter)
		frame()
		if !ui.PopupOpen(id) || ui.Focus() != core.IDSeq(id, 1) || len(h.queue) != 0 {
			t.Fatal("launch key also opened a file or stole focus")
		}
	}
	open()
	key(input.KeyEnd)
	if p.debug.pointRow != 95 || p.debug.scroll <= 0 {
		t.Fatal("last point unreachable")
	}
	key(input.KeyPageUp)
	if p.debug.pointRow >= 95 {
		t.Fatal("cannot page up")
	}
	key(input.KeyEscape)
	if ui.AnyPopup() || ui.Focus() != 0 || !p.wantFocus {
		t.Fatal("stale popup focus")
	}
	open()
	in.ApplyText([]byte("COINS"))
	frame()
	if p.debug.search != "COINS" || p.debug.pointRow != 0 || p.debug.scroll != 0 {
		t.Fatal("filter did not reset selection")
	}
	key(input.KeyEnter)
	if ui.AnyPopup() || len(h.queue) != 1 || p.doc.Dirty() {
		t.Fatal("cannot jump to matching condition")
	}
}
