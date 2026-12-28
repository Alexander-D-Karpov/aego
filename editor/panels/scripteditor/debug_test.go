package scripteditor

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/code"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/workspace"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func TestGutterAndBreakpointEditor(t *testing.T) {
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Editor()
	in := new(input.State)
	s := new(debugger.Session)
	h := &Host{debug: debugView{session: s}, d: Deps{Commands: command.New()}}
	p := &Panel{host: h, doc: &document.ScriptDocument{Path: "scripts/player.aes", Code: code.New([]byte("package game\nfunc Step() {}"))}, fid: core.IDOf("test-code")}
	h.active = p
	for _, cmd := range h.debugCommands() {
		if err := h.d.Commands.Register(cmd); err != nil {
			t.Fatal(err)
		}
	}
	frame := func() {
		ui.Begin(in, mathx.Vec2{X: 800, Y: 600}, 1)
		p.debugGutter(ui, mathx.Rect{X: 8, Y: 32, W: 16, H: 20}, 2, false)
		p.debugMenu(ui)
		p.debugHeader(ui, mathx.Rect{W: 780, H: 26}, 775)
		ui.End()
		in.BeginFrame()
	}
	click := func(pos mathx.Vec2, button input.Button) {
		in.ApplyMouseMove(pos, mathx.Vec2{})
		in.ApplyMouseDown(pos, button)
		frame()
		in.ApplyMouseUp(pos, button)
		frame()
	}
	at := mathx.Vec2{X: 14, Y: 40}
	click(at, input.MouseLeft)
	if len(s.Points) != 1 || s.Points[0].Line != 2 {
		t.Fatal(s.Points)
	}
	click(at, input.MouseRight)
	menu := core.IDSeq(p.fid, 801)
	if !ui.PopupOpen(menu) {
		t.Fatal("missing gutter menu")
	}
	key := core.IDSeq(menu, 100)
	for _, test := range []struct {
		id   int
		text string
	}{{3, "dt > 0"}, {4, "dt={dt}"}} {
		ui.SetFocus(core.IDSeq(key, test.id))
		in.ApplyText([]byte(test.text))
		frame()
		ui.CancelFocus()
	}
	if b := s.Points[0]; b.Condition != "dt > 0" || b.Log != "dt={dt}" {
		t.Fatal(b)
	}
	ui.ClosePopup(menu)
	if err := h.d.Commands.Run("code.breakpoints"); err != nil {
		t.Fatal(err)
	}
	frame()
	if !ui.PopupOpen(core.IDSeq(p.fid, 820)) {
		t.Fatal("list not opened")
	}
	ui.ClosePopup(core.IDSeq(p.fid, 820))
	click(at, input.MouseLeft)
	if len(s.Points) != 0 {
		t.Fatal("not removed")
	}
}

func TestCompareLoadedSource(t *testing.T) {
	var d sourceComparison
	d.compare("α\nb\nreturn\n", "α\nновое\nb\nreturn\n")
	if d.first != 2 || len(d.old) != 0 || len(d.new) != 1 || d.new[0] != "новое" {
		t.Fatal(d)
	}
	d.compare("a\nb\nc", "a\nchanged")
	if d.first != 2 || len(d.old) != 2 || len(d.new) != 1 {
		t.Fatal(d)
	}
}

func TestFileRunAndRerunControls(t *testing.T) {
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Editor()
	in := new(input.State)
	var requests []context.TestRequest
	var run context.TestRun
	h := &Host{d: Deps{Tests: &run, RunTests: func(req context.TestRequest) error {
		requests = append(requests, req)
		run = context.TestRun{Request: req, Running: true}
		return nil
	}}}
	p := &Panel{host: h, doc: &document.ScriptDocument{Path: "scripts/item_test.aes", Code: code.New([]byte("package game"))}, fid: core.IDOf("tests")}
	frame := func() {
		ui.Begin(in, mathx.Vec2{X: 800, Y: 600}, 1)
		p.testHeader(ui, mathx.Rect{W: 780, H: 26}, 775)
		ui.End()
		in.BeginFrame()
	}
	click := func(x, y float32) {
		pos := mathx.Vec2{X: x, Y: y}
		in.ApplyMouseMove(pos, mathx.Vec2{})
		in.ApplyMouseDown(pos, input.MouseLeft)
		frame()
		in.ApplyMouseUp(pos, input.MouseLeft)
		frame()
	}
	click(760, 14)
	if len(requests) != 1 || requests[0].File != p.doc.Path || requests[0].Case != "" {
		t.Fatal(requests)
	}
	run = context.TestRun{Request: requests[0], Cases: []context.TestCase{{Name: "game.TestA", Failure: "failure"}, {Name: "game.TestB"}}}
	run.Request.Seed = 91
	click(730, 14)
	frame()
	if !ui.PopupOpen(core.IDSeq(p.fid, 841)) {
		t.Fatal("missing file results")
	}
	click(782, 26+ui.Theme.RowHeight*1.5+6)
	if len(requests) != 2 || requests[1].Case != "game.TestA" || requests[1].Seed != 91 {
		t.Fatal("repeating wrong test", requests)
	}
}

func TestSingleCaseGutter(t *testing.T) {
	ws, err := workspace.Open(workspace.Config{Root: t.TempDir(), Module: "game"})
	if err != nil {
		t.Fatal(err)
	}
	const name = "scripts/shared/shared_test.aes"
	data := []byte("package shared\n// func TestFake() {}\nfunc TestOne() {}\nfunc TestWithArg(x int) {}\nfunc Testlower() {}\n")
	c := code.New(data)
	var requested context.TestRequest
	var publish func()
	h := &Host{ws: ws, d: Deps{Tests: &context.TestRun{}, RunTests: func(req context.TestRequest) error { requested = req; return nil }, Submit: func(fn func()) { fn() }, OnMain: func(fn func()) { publish = fn }}}
	p := &Panel{host: h, doc: &document.ScriptDocument{Path: name, Code: c}, fid: core.IDOf("test-case")}
	h.panels = map[string]*Panel{name: p}
	p.indexTests()
	c.Replace(0, 0, "\n")
	publish()
	if len(p.tests.names) != 0 {
		t.Fatal("published outdated results")
	}
	p.indexTests()
	publish()
	if len(p.tests.names) != 1 || p.tests.names[4] != "game/shared.TestOne" {
		t.Fatal(p.tests.names)
	}
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Editor()
	in := new(input.State)
	frame := func() {
		ui.Begin(in, mathx.Vec2{X: 320, Y: 220}, 1)
		p.testGutter(ui, mathx.Rect{X: 2, Y: 60, W: 20, H: 20}, 4)
		ui.End()
		in.BeginFrame()
	}
	pos := mathx.Vec2{X: 10, Y: 70}
	in.ApplyMouseMove(pos, mathx.Vec2{})
	in.ApplyMouseDown(pos, input.MouseLeft)
	frame()
	in.ApplyMouseUp(pos, input.MouseLeft)
	frame()
	if requested.Case != "game/shared.TestOne" || requested.File != name {
		t.Fatal(requested)
	}
}

func TestResultNavigation(t *testing.T) {
	for _, file := range []string{"tests/scenarios/level.scenario.json", "scripts/item_test.aes"} {
		t.Run(file, func(t *testing.T) {
			h, ed, d, _, _ := codeCloseFixture(t)
			h.d.Now = func() float64 { return 0 }
			if err := document.WriteAtomic(ed.Docs.Abs(file), []byte("first\nsecond\nthird\n")); err != nil {
				t.Fatal(err)
			}
			doc, err := ed.Docs.OpenScript(file)
			if err != nil {
				t.Fatal(err)
			}
			p := h.show(doc)
			p.tests.hash = p.documentHash()
			item := context.TestCase{File: file, Seed: "9223372036854775807", Name: "game.Test", Failure: "mismatch", Target: file, TargetLine: 1}
			if context.IsScenario(file) {
				item.Steps = []context.TestStep{{Line: 2, Step: 1}, {Line: 3, Step: 2, Failed: true, Expected: "12", Actual: "13"}}
			} else {
				item.Stack = []context.TestFrame{{File: d.Path, Line: 1, Column: 4, Function: "game.Call"}}
			}
			run := context.TestRun{Request: context.TestRequest{File: file}, Cases: []context.TestCase{item}}
			h.d.Tests = &run
			h.d.RunTests = func(context.TestRequest) error { t.Fatal("unexpected rerun"); return nil }
			ui := core.New(text.NewFont(14, 1, 18, 14))
			ui.Theme = theme.Editor()
			in := new(input.State)
			frame := func() {
				ui.Begin(in, mathx.Vec2{X: 800, Y: 600}, 1)
				p.testHeader(ui, mathx.Rect{W: 780, H: 26}, 775)
				ui.End()
				in.BeginFrame()
			}
			click := func(x, y float32) {
				pos := mathx.Vec2{X: x, Y: y}
				in.ApplyMouseMove(pos, mathx.Vec2{})
				in.ApplyMouseDown(pos, input.MouseLeft)
				frame()
				in.ApplyMouseUp(pos, input.MouseLeft)
				frame()
				frame()
			}
			if context.IsScenario(file) {
				click(705, 14)
			} else {
				click(730, 14)
			}
			row := ui.Theme.RowHeight
			if context.IsScenario(file) {
				if len(p.scenarioLines()[3]) != 1 {
					t.Fatal("missing result in gutter")
				}
				click(515, 26+row*4.5+24)
				drainCodeClose(t, h)
				if h.active != p || doc.Code.Cursor() != doc.Code.LineStart(2) {
					t.Fatal("wrong scenario step", doc.Code.Cursor())
				}
				doc.Code.Replace(0, 0, "\n")
				if len(p.scenarioLines()) != 0 {
					t.Fatal("stale markers")
				}
			} else {
				click(418, 26+row*1.5+6)
				if p.tests.expanded != 1 {
					t.Fatal("stack hidden")
				}
				click(510, 26+row*2.5+12)
				drainCodeClose(t, h)
				if h.active == nil || h.active.doc != d || d.Code.Cursor() != 3 {
					t.Fatal("wrong stack location", d.Code.Cursor())
				}
			}
		})
	}
}

func TestDeveloperToolsUsesClickedSplit(t *testing.T) {
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Editor()
	in := new(input.State)
	s := new(debugger.Session)
	h := &Host{debug: debugView{session: s}, d: Deps{Commands: command.New()}}
	doc := &document.ScriptDocument{Path: "scripts/player.aes", Code: code.New([]byte("package game\nfunc Step() {}"))}
	first := &Panel{host: h, doc: doc, fid: core.IDOf("first")}
	p := &Panel{host: h, doc: doc, fid: core.IDOf("second"), ownSet: true, ownRev: doc.Code.Rev(), own: code.Selection{Anchor: 13, Head: 13}}
	h.active = first
	for _, d := range h.debugCommands() {
		if err := h.d.Commands.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	frame := func() {
		ui.Begin(in, mathx.Vec2{X: 800, Y: 600}, 1)
		p.toolsHeader(ui, mathx.Rect{W: 200, H: 26}, 195)
		ui.End()
		in.BeginFrame()
	}
	click := func(x, y float32) {
		pos := mathx.Vec2{X: x, Y: y}
		in.ApplyMouseMove(pos, mathx.Vec2{})
		in.ApplyMouseDown(pos, input.MouseLeft)
		frame()
		in.ApplyMouseUp(pos, input.MouseLeft)
		frame()
		frame()
	}
	click(180, 12)
	if !ui.PopupOpen(core.IDSeq(p.fid, 850)) || h.active != p {
		t.Fatal("did not activate clicked view")
	}
	click(220, 26+ui.Theme.Padding+ui.Theme.RowHeight/2)
	if len(s.Points) != 1 || s.Points[0].Line != 2 || ui.AnyPopup() {
		t.Fatalf("points %v, menu open %v", s.Points, ui.AnyPopup())
	}
	if doc.Dirty() {
		t.Fatal("debugging modified the script")
	}
}

func TestScenarioClipControls(t *testing.T) {
	h, ed, _, _, _ := codeCloseFixture(t)
	h.d.Now = func() float64 { return 0 }
	const file = "tests/scenarios/reward.scenario.json"
	const raw = `{"fixedHz":60,"maxFrames":90,"movie":{"first":5,"last":22}}`
	if err := document.WriteAtomic(ed.Docs.Abs(file), []byte(raw)); err != nil {
		t.Fatal(err)
	}
	doc, err := ed.Docs.OpenScript(file)
	if err != nil {
		t.Fatal(err)
	}
	p := h.show(doc)
	h.d.Tests = &context.TestRun{}
	var requests []context.TestRequest
	h.d.RunTests = func(req context.TestRequest) error { requests = append(requests, req); return nil }
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Editor()
	in := new(input.State)
	frame := func() {
		ui.Begin(in, mathx.Vec2{X: 800, Y: 600}, 1)
		p.testHeader(ui, mathx.Rect{W: 780, H: 26}, 775)
		ui.End()
		in.BeginFrame()
	}
	click := func(x, y float32) {
		pos := mathx.Vec2{X: x, Y: y}
		in.ApplyMouseMove(pos, mathx.Vec2{})
		in.ApplyMouseDown(pos, input.MouseLeft)
		frame()
		in.ApplyMouseUp(pos, input.MouseLeft)
		frame()
		frame()
	}
	click(755, 14)
	row := ui.Theme.RowHeight + ui.Theme.Spacing
	click(506, 26+ui.Theme.Padding+3.5*row)
	click(607, 26+ui.Theme.Padding+5.5*row)
	if len(requests) != 1 || !requests[0].Render || requests[0].File != file || requests[0].Movie != (context.RecordingRange{First: 5, Last: 22, Audio: true}) || doc.Dirty() || string(doc.Code.Bytes()) != raw {
		t.Fatalf("requests %+v, range %+v, row %g", requests, p.tests.movie, row)
	}
	run := h.d.Tests
	run.Request, run.Running = requests[0], true
	h.d.StopDebugTest = func() { run.Running = false; run.Cancelled = true }
	click(727, 14)
	if !run.Cancelled || run.Running || len(requests) != 1 {
		t.Fatal("render did not stop", requests)
	}
	click(691, 14)
	if !ui.PopupOpen(core.IDSeq(p.fid, 841)) {
		t.Fatal("missing retry")
	}
	click(502, 26+ui.Theme.Padding+0.5*row)
	if len(requests) != 2 || requests[1] != requests[0] || doc.Dirty() {
		t.Fatal("changed settings on retry", requests)
	}
}

func TestDeveloperToolsShortWindow(t *testing.T) {
	previous := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(previous) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, scale := range []float32{1, 1.5, 2} {
			i18n.Default().SetLanguage(lang)
			ui := core.New(text.NewFont(14, 1, 18, 14))
			ui.Theme = theme.Editor()
			if scale != 1 {
				ui.Theme = theme.Light()
			}
			in := new(input.State)
			reg := command.New()
			h := &Host{d: Deps{Commands: reg}}
			p := &Panel{host: h, doc: &document.ScriptDocument{Path: "tests/scenarios/reward.scenario.json", Code: code.New(nil)}, fid: core.IDOf("short")}
			var ran []string
			for _, key := range []string{CommandScenarioPlan, CommandDebugScenario, CommandRenderScenario, CommandProfileScenario, CommandTestFile, "play.run_tests", CommandCreateTest, CommandProblems, "help.crash_reports", "file.project_settings", "file.export"} {
				if err := reg.Register(command.Desc{ID: key, Name: "An action with a title wider than a compact editor", Enabled: func() bool { return key != "file.project_settings" }, Run: func() error { ran = append(ran, key); return nil }}); err != nil {
					t.Fatal(err)
				}
			}
			id := core.IDSeq(p.fid, 850)
			frame := func() {
				ui.Begin(in, mathx.Vec2{X: 260, Y: 160}, scale)
				p.toolsHeader(ui, mathx.Rect{W: 250, H: 26}, 240)
				ui.End()
				in.BeginFrame()
			}
			key := func(k input.Scancode) {
				in.ApplyKeyDown(k, 0, 0, false)
				frame()
				in.ApplyKeyUp(k, 0, 0)
				frame()
			}
			show := func() {
				p.tools = toolMenu{}
				ui.OpenPopup(id, mathx.Vec2{X: 220, Y: 26})
				ui.SetFocus(id)
				frame()
				frame()
			}
			show()
			key(input.KeyEnd)
			if p.tools.selected != "file.export" || p.tools.scroll <= 0 {
				t.Fatal(lang, scale, p.tools)
			}
			key(input.KeyUp)
			if p.tools.selected != "help.crash_reports" {
				t.Fatal(p.tools)
			}
			key(input.KeyDown)
			key(input.KeyEnter)
			if ui.AnyPopup() || len(ran) != 1 || ran[0] != "file.export" {
				t.Fatal(ran)
			}
			show()
			pos := mathx.Vec2{X: 85, Y: 132}
			in.ApplyWheel(pos, mathx.Vec2{Y: -20})
			frame()
			if p.tools.scroll <= 0 {
				t.Fatal("no wheel scroll")
			}
			in.ApplyMouseMove(pos, mathx.Vec2{})
			in.ApplyMouseDown(pos, input.MouseLeft)
			frame()
			in.ApplyMouseUp(pos, input.MouseLeft)
			frame()
			if ui.AnyPopup() || len(ran) != 2 || ran[1] != "file.export" {
				t.Fatal(lang, scale, ran, p.tools)
			}
			show()
			key(input.KeyEscape)
			if ui.AnyPopup() || len(ran) != 2 {
				t.Fatal("escape ran command")
			}
		}
	}
}
