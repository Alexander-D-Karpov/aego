package scripteditor

import (
	"bytes"
	"fmt"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/script/workspace"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const CommandDebugScenario = "code.debug_scenario"
const CommandStopScenario = "code.stop_scenario"
const CommandRenderScenario = "code.render_scenario"
const CommandProfileScenario = "code.profile_scenario"
const CommandTestFile = "code.test_file"
const CommandTestResults = "code.test_results"

type fileTests struct {
	preview    scenarioPreview
	results    codeSearch
	resultCase *context.TestCase
	resultLang string
	history    testDraft
	tapes      tapePicker
	recordings *recordingPicker
	positions  positionPicker
	movie      scenarioRecording
	lastCase   *context.TestCase
	byLine     map[int][]context.TestStep
	hash       [32]byte
	indexed    [32]byte
	indexing   bool
	names      map[int]string
	testPicker
}

func (h *Host) canStopScenario() bool {
	run := h.d.Tests
	return h.d.StopDebugTest != nil && run != nil && run.Running && (run.Request.Debug || run.Request.Render)
}

func (h *Host) resultsCommand() command.Desc {
	return command.Desc{ID: CommandTestResults, Name: "Show Test Results", Category: "Scripts", Order: 524, Icon: "ui.search",
		Enabled: func() bool {
			run := h.d.Tests
			if h.active == nil || run.Running || run.Request.File != h.active.doc.Path {
				return false
			}
			return workspace.IsTest(run.Request.File) || context.IsTestFixture(run.Request.File)
		},
		Run: func() error {
			h.active.tests.requested = true
			return nil
		}}
}

func (h *Host) testFile(p *Panel, cmd string) error {
	return p.runFile(context.TestRequest{Debug: cmd == CommandDebugScenario, Profile: cmd == CommandProfileScenario, Render: cmd == CommandRenderScenario})
}

func (p *Panel) runFile(req context.TestRequest) error {
	req.File, req.Seed = p.doc.Path, 1
	p.tests.hash = p.documentHash()
	p.tests.testPicker = testPicker{}
	return p.host.d.RunTests(req)
}

func (p *Panel) testHeader(ui *core.Context, bar mathx.Rect, right float32) float32 {
	if p.host.d.Tests == nil || p.host.d.RunTests == nil {
		return right
	}
	run := p.host.d.Tests
	if p.tests.resultCase != nil && (run.Stale || len(run.Cases) != 1 || &run.Cases[0] != p.tests.resultCase) {
		p.tests.results, p.tests.resultCase = codeSearch{}, nil
	}
	id := core.IDSeq(p.fid, 841)
	request := p.tests.requested
	p.tests.requested = false
	if run.Request.File != p.doc.Path || run.Running {
		p.closeResults(ui, id)
	}
	if bar.W < 120 && !request && !ui.PopupOpen(id) {
		return right
	}
	if context.IsScenario(p.doc.Path) && bar.W >= 230 {
		right = p.scenarioRecordingButton(ui, bar, right, run.Running)
	}
	b := mathx.Rect{X: right - bar.H, Y: bar.Y + 1, W: bar.H - 2, H: bar.H - 2}
	start := core.IDSeq(p.fid, 840)
	label := i18n.Tr("editor.scripteditor.run_file", "Run this file with unsaved scripts")
	if bar.W < 120 {
		b = mathx.Rect{X: bar.X, Y: bar.Y}
	} else if p.host.canStopScenario() && run.Request.File == p.doc.Path {
		label = i18n.Tr("editor.command.code.stop_scenario", "Stop Scenario")
		if widgets.IconButtonRect(ui, start, b, "play.stop") {
			p.host.d.StopDebugTest()
		}
	} else if run.Running {
		ui.MouseOver(start, b)
		widgets.IconIn(ui, b, "play.start", ui.Theme.TextDim)
		label = i18n.Tr("editor.scripteditor.testing", "Running tests…")
	} else if widgets.IconButtonRect(ui, start, b, "play.start") {
		if err := p.host.testFile(p, CommandTestFile); err != nil {
			p.flash(ui.Time, err.Error())
		}
	}
	if bar.W >= 120 {
		widgets.Tooltip(ui, start, label)
	}
	if run.Request.File != p.doc.Path || run.Running || bar.W < 200 && !request && !ui.PopupOpen(id) {
		return b.X - 2
	}
	var passed int
	for _, v := range run.Cases {
		if v.Failure == "" {
			passed++
		}
	}
	title := fmt.Sprintf("%d / %d", passed, len(run.Cases))
	stale := run.Stale || p.tests.hash != p.documentHash()
	col := ui.Theme.Text
	if run.Cancelled {
		title = i18n.Tr("editor.scripteditor.test_stopped", "Stopped")
		col = ui.Theme.TextDim
	} else if run.Error != "" || passed < len(run.Cases) {
		if len(run.Cases) == 0 {
			title = i18n.Tr("editor.scripteditor.test_failed", "Failed")
		}
		col = ui.Theme.Error
	}
	if stale {
		title = i18n.Tr("editor.scripteditor.tests_stale", "Outdated")
		col = ui.Theme.TextDim
	}
	w := min(ui.TextSize(title).X+12, max(0, b.X-bar.X-3))
	b.X -= w + 3
	b.W = w
	visible := bar.W >= 200
	if !visible {
		b = mathx.Rect{X: bar.X, Y: bar.Y}
	}
	if request || visible && ui.Clicked(id, b) {
		p.tests.testPicker = testPicker{}
		if stale || run.Cancelled {
			ui.OpenPopup(id, mathx.Vec2{X: b.X, Y: bar.Y + bar.H})
		} else {
			p.openSearch(ui, id, b)
			if enterKey(ui) {
				return b.X - 2
			}
		}
	}
	if visible {
		ui.TextIn(b, widgets.Elide(ui, title, b.W), col, core.AlignCenter)
		widgets.Tooltip(ui, id, i18n.Tr("editor.scripteditor.test_results", "View results and rerun a test"))
	}
	if p.beginSearch(ui, id, 400) {
		p.testList(ui, id, *run, stale)
		ui.EndPopup()
	}
	return b.X - 2
}

func (p *Panel) testList(ui *core.Context, id core.ID, run context.TestRun, stale bool) {
	if stale {
		widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.test_again", "Run the file again to refresh locations."))
		return
	}
	if run.Cancelled || run.Error != "" && run.Request.Render {
		if widgets.Button(ui, i18n.Tr("editor.scripteditor.test_repeat", "Run again with the same settings")) || enterKey(ui) {
			p.repeatTest(ui, id, run.Request, run.Request.Case)
			return
		}
		if run.Cancelled {
			return
		}
	}
	if run.Error != "" {
		p.testErrors(ui, id, run)
		return
	}
	if context.IsTestFixture(p.doc.Path) && len(run.Cases) == 1 && (len(run.Cases[0].Steps) > 0 || len(run.Cases[0].Artifacts) > 0) {
		p.stepList(ui, id, &run.Cases[0], run.Request)
		return
	}
	p.pickTest(ui, id, run)
}

func (p *Panel) indexTests() {
	h := p.host
	if h.ws == nil || h.d.Submit == nil || h.d.OnMain == nil || p.tests.indexing || p.tests.indexed == p.documentHash() {
		return
	}
	req := p.request()
	pkg, ok := h.ws.PackageOf(req.path)
	if !ok {
		return
	}
	data := bytes.Clone(req.code.Bytes())
	hash := p.documentHash()
	p.tests.indexing = true
	h.d.Submit(func() {
		names := workspace.TestNames(req.path, pkg, data)
		h.d.OnMain(func() {
			if !p.requestCurrent(req) || !h.owns(p) {
				return
			}
			p.tests.indexing = false
			if hash == p.documentHash() {
				p.tests.indexed, p.tests.names = hash, names
			}
		})
	})
}

func (p *Panel) testGutter(ui *core.Context, r mathx.Rect, line int) {
	if p.tests.indexed != p.documentHash() {
		return
	}
	name := p.tests.names[line]
	if name == "" {
		return
	}
	id := core.IDSeq(core.IDSeq(p.fid, 842), line)
	run := p.host.d.Tests
	if run.Running {
		ui.MouseOver(id, r)
		widgets.IconIn(ui, r, "play.start", ui.Theme.TextDim)
	} else if widgets.IconButtonRect(ui, id, r, "play.start") {
		if err := p.runFile(context.TestRequest{Case: name}); err != nil {
			p.flash(ui.Time, err.Error())
		}
	}
	widgets.Tooltip(ui, id, i18n.Tr("editor.scripteditor.run_named", "Run {name} with unsaved scripts", i18n.Str("name", name)))
}
