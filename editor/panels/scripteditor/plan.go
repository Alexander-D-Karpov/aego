package scripteditor

import (
	"fmt"
	"strconv"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project/scenario"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const CommandScenarioPlan = "code.scenario_plan"

type scenarioPreview struct {
	plan     scenario.Plan
	revision uint64
	open     bool
	codeSearch
}

func (h *Host) planCommand() command.Desc {
	return command.Desc{
		ID: CommandScenarioPlan, Name: "Inspect Scenario Steps", Category: "Scripts", Icon: "ui.search", Order: 519,
		Enabled: func() bool { return h.active != nil && context.IsTestFixture(h.active.doc.Path) },
		Run: func() error {
			p := h.active
			plan := h.d.InspectScenario(p.doc.Path, p.doc.Code.Bytes())
			d := scenarioPreview{plan: plan, revision: p.doc.Code.Rev(), open: true}
			for i, step := range plan.Steps {
				d.labels = append(d.labels, planLabel(i+1, step))
			}
			d.filter()
			p.tests.preview = d
			return nil
		},
	}
}

func planLabel(n int, s scenario.Step) string {
	unit, at := i18n.Tr("editor.scripteditor.plan_tick", "tick"), s.Tick
	if s.Frame > 0 {
		unit, at = i18n.Tr("editor.scripteditor.plan_frame", "frame"), s.Frame
	}
	label := fmt.Sprintf("#%d  %s %d · %s · %s", n, unit, at, s.Phase, s.Kind)
	if s.Phase == "UI" {
		label = fmt.Sprintf("#%d  UI · %s", n, s.Kind)
	}
	if s.Target != "" {
		label += "  " + s.Target
	}
	if s.Value != "" {
		label += " = " + s.Value
	}
	if s.WithinFrames > 0 {
		label += " · " + i18n.Tr("editor.scripteditor.plan_wait", "up to {n} frames", i18n.Str("n", strconv.Itoa(s.WithinFrames)))
	}
	return label
}

func (p *Panel) planPopup(ui *core.Context, b mathx.Rect) {
	d := &p.tests.preview
	id := core.IDSeq(p.fid, 855)
	if d.open {
		d.open = false
		p.openSearch(ui, id, b)
		if enterKey(ui) {
			return
		}
	}
	if !p.beginSearch(ui, id, 500) {
		if d.labels != nil || d.plan.Error != "" {
			*d = scenarioPreview{}
		}
		return
	}
	defer ui.EndPopup()
	p.host.active = p
	if d.revision != p.doc.Code.Rev() {
		widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.plan_stale", "The file changed. Inspect the steps again."))
		return
	}
	jump := func(line int) {
		ui.ClosePopup(id)
		ui.CancelFocus()
		p.host.Goto(context.At(p.doc.Path, max(1, line), 1))
	}
	plan := d.plan
	if plan.Error != "" {
		wid := core.IDSeq(id, 4)
		r := ui.Cursor().Next(0)
		label := fmt.Sprintf("%d · %s", plan.Line, plan.Error)
		if widgets.ButtonRect(ui, wid, r, widgets.Elide(ui, label, r.W-10)) {
			jump(plan.Line)
		}
		widgets.Tooltip(ui, wid, label)
		return
	}
	rate := fmt.Sprintf(" · %d Hz", plan.FixedHz)
	if plan.FPS > 0 {
		rate = fmt.Sprintf(" · %d FPS", plan.FPS)
	}
	widgets.Label(ui, i18n.Tr("editor.scripteditor.scenario_seed", "Scenario seed {seed}", i18n.Str("seed", plan.Seed))+rate)
	d.list(ui, id, 5, nil, func(i int) { jump(plan.Steps[i].Line) })
	cmd := CommandTestFile
	if plan.NeedsRender {
		cmd = CommandRenderScenario
	}
	reg := p.host.d.Commands
	if desc, ok := reg.Get(cmd); ok && reg.Enabled(cmd) && widgets.Button(ui, desc.Title()) {
		ui.ClosePopup(id)
		reg.RunFromSearch(cmd)
	}
}
