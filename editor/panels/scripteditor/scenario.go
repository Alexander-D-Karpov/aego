package scripteditor

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/sysopen"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project/scenario"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (p *Panel) scenarioLines() map[int][]context.TestStep {
	r := p.host.d.Tests
	if r == nil || r.Running || r.Stale || r.Request.File != p.doc.Path || len(r.Cases) != 1 || p.tests.hash != p.documentHash() {
		p.tests.lastCase, p.tests.byLine = nil, nil
		return nil
	}
	item := &r.Cases[0]
	if item != p.tests.lastCase {
		p.tests.lastCase = item
		p.tests.byLine = make(map[int][]context.TestStep)
		for _, s := range item.Steps {
			p.tests.byLine[s.Line] = append(p.tests.byLine[s.Line], s)
		}
	}
	return p.tests.byLine
}

func stepText(s context.TestStep) string {
	result := fmt.Sprintf("#%d  %s", s.Step, s.Kind)
	if s.Target != "" {
		result += "  " + s.Target
	}
	if s.Value != "" && s.Expected == "" {
		result += " = " + s.Value
	}
	result += "  ·  " + s.Phase
	if s.TargetTick > 0 {
		result += fmt.Sprintf(" %s %d", i18n.Tr("editor.scripteditor.plan_tick", "tick"), s.TargetTick)
	} else if s.TargetFrame > 0 {
		result += fmt.Sprintf(" %s %d", i18n.Tr("editor.scripteditor.plan_frame", "frame"), s.TargetFrame)
	}
	result += "  ·  " + i18n.Tr("editor.scripteditor.step_clock", "Frame {frame} · Tick {tick}", i18n.Str("frame", strconv.Itoa(s.Frame)), i18n.Str("tick", strconv.FormatUint(s.Tick, 10)))
	if s.Expected != "" || s.Actual != "" {
		result += "  ·  " + i18n.Tr("editor.scripteditor.step_values", "Expected {expected}, got {actual}", i18n.Str("expected", s.Expected), i18n.Str("actual", s.Actual))
	}
	if s.LastEvent != "" {
		result += "  ·  " + i18n.Tr("editor.scripteditor.plan_last", "Last event {event}", i18n.Str("event", s.LastEvent))
	}
	return result
}

func (p *Panel) stepMarker(ui *core.Context, r mathx.Rect, line int, steps []context.TestStep) {
	if len(steps) == 0 {
		return
	}
	id := core.IDSeq(core.IDSeq(p.fid, 843), line)
	drawStepStatus(ui, r, steps[len(steps)-1])
	if ui.MouseOver(id, r) {
		var lines []string
		for _, s := range steps[max(0, len(steps)-5):] {
			lines = append(lines, stepText(s))
		}
		widgets.Tooltip(ui, id, strings.Join(lines, "\n"))
	}
}

func (p *Panel) stepList(ui *core.Context, id core.ID, item *context.TestCase, req context.TestRequest) {
	header := ui.Cursor().Next(0)
	button := mathx.Rect{X: header.X + header.W - header.H, Y: header.Y, W: header.H, H: header.H}
	header.W = max(0, header.W-header.H-4)
	seed := i18n.Tr("editor.scripteditor.scenario_seed", "Scenario seed {seed}", i18n.Str("seed", item.Seed))
	ui.TextIn(header, widgets.Elide(ui, seed, header.W), ui.Theme.Text, core.AlignLeft)
	if widgets.IconButton(ui, core.IDSeq(id, 6), button, "play.start", i18n.Tr("editor.scripteditor.run_case", "Run only this test with the same seed")) {
		p.repeatTest(ui, id, req, item.Name)
		return
	}
	reserved := float32(4)
	if item.Report != nil {
		reserved++
		if widgets.Button(ui, i18n.Tr("editor.command.code.review_recording", "Review Input Recording")) {
			p.host.reviewReport(item.Report)
			ui.ClosePopup(id)
			return
		}
	}
	if m := item.Movie; m != nil {
		reserved += 2
		widgets.Label(ui, fmt.Sprintf("%d × %d  ·  %d FPS  ·  %s", m.Width, m.Height, m.FPS, m.Codec))
		widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.movie_result", "{frames} frames · {samples} samples · {dropped} dropped", i18n.Str("frames", strconv.Itoa(m.Frames)), i18n.Str("samples", strconv.Itoa(m.Samples)), i18n.Str("dropped", strconv.Itoa(m.Dropped))))
	}
	if len(item.Artifacts) > 0 {
		reserved++
		if widgets.Button(ui, sysopen.RevealLabel()) {
			if err := sysopen.Reveal(filepath.FromSlash(item.Artifacts[0])); err != nil {
				p.host.d.Notices.Notify(context.LevelError, err.Error())
			}
			ui.ClosePopup(id)
		}
	}
	if item.Failure != "" {
		reserved++
		row := ui.Cursor().Next(0)
		key := core.IDSeq(id, 3)
		label := item.Failure
		switch item.Code {
		case scenario.WaitTimeout:
			label = i18n.Tr("editor.scripteditor.wait_timeout", "The condition was still false when the wait ended")
		case scenario.FrameLimit:
			label = i18n.Tr("editor.scripteditor.frame_limit", "The scenario reached its frame limit before this step")
		}
		if widgets.ButtonRect(ui, key, row, widgets.Elide(ui, label, row.W-12)) {
			p.host.Goto(context.At(item.Target, max(1, item.TargetLine), 1))
			ui.ClosePopup(id)
		}
		widgets.Tooltip(ui, key, item.Failure)
	}
	if len(item.Steps) == 0 {
		return
	}
	d := &p.tests.results
	if lang := i18n.Default().Language(); item != p.tests.resultCase || lang != p.tests.resultLang {
		p.tests.resultCase, p.tests.resultLang = item, lang
		*d = codeSearch{labels: make([]string, len(item.Steps))}
		for i, s := range item.Steps {
			d.labels[i] = stepText(s)
		}
		d.filter()
	}
	d.list(ui, id, reserved, item.Steps, func(index int) {
		p.resultLocation(ui, id, context.At(item.File, item.Steps[index].Line, 1))
	})
}

func drawStepStatus(ui *core.Context, r mathx.Rect, s context.TestStep) {
	icon, col := "status.ok", ui.Theme.Ok
	if s.Failed {
		icon, col = "log.error", ui.Theme.Error
	}
	widgets.IconIn(ui, r, icon, col)
}
