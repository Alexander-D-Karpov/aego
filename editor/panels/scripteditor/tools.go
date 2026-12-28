package scripteditor

import (
	"path"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (p *Panel) assetSource() bool {
	ext := path.Ext(p.doc.Path)
	return strings.HasPrefix(ext, ".ae") || ext == ".meta"
}

func (p *Panel) toolsHeader(ui *core.Context, bar mathx.Rect, right float32) float32 {
	reg := p.host.d.Commands
	script := path.Ext(p.doc.Path) == ".aes"
	if reg == nil || (!script && !context.IsTestFixture(p.doc.Path) && !p.assetSource()) {
		return right
	}
	if bar.W < 80 {
		p.toolPopups(ui, mathx.Rect{X: bar.X, Y: bar.Y})
		return right
	}
	id := core.IDSeq(p.fid, 850)
	b := mathx.Rect{X: right - bar.H, Y: bar.Y + 1, W: bar.H - 2, H: bar.H - 2}
	if widgets.IconButtonRect(ui, id, b, "ui.more") {
		p.host.active = p
		p.tools = toolMenu{}
		ui.SetFocus(id)
		ui.OpenPopup(id, mathx.Vec2{X: b.X, Y: bar.Y + bar.H})
	}
	widgets.Tooltip(ui, id, i18n.Tr("editor.scripteditor.tools", "Developer tools"))
	p.toolPopups(ui, b)
	if ui.BeginPopup(id, min(360, ui.Size().X)) {
		p.host.active = p
		chosen := p.tools.menu(ui, id, p.toolCommands(reg, script))
		ui.EndPopup()
		if chosen != "" {
			ui.ClosePopup(id)
			ui.SetFocus(0)
			p.wantFocus = chosen != CommandProblems && chosen != CommandDependencies && chosen != CommandExportAsset && chosen != "code.asset_references" && chosen != "file.project_settings" && chosen != "file.export"
			if err := reg.RunFromSearch(chosen); err != nil {
				p.flash(ui.Time, err.Error())
			}
		}
	} else if ui.Focus() == id {
		p.wantFocus = ui.KeyPressed(input.KeyEscape)
		ui.SetFocus(0)
	}
	return b.X - 2
}

func (p *Panel) toolPopups(ui *core.Context, b mathx.Rect) {
	if b.W == 0 {
		p.dismissTool(ui, 850)
	}
	p.historyPopup(ui, b)
	if p.host.d.Tapes != nil {
		p.tapePopup(ui, b)
		p.positionPopup(ui, b)
	}
	if path.Ext(p.doc.Path) == ".aes" && p.host.debug.session != nil {
		p.stopFilters(ui, b)
	} else if context.IsTestFixture(p.doc.Path) {
		p.planPopup(ui, b)
		if context.IsScenario(p.doc.Path) {
			p.recordingPopup(ui, b)
		}
	}
}

func (p *Panel) dismissTool(ui *core.Context, n int) {
	id := core.IDSeq(p.fid, n)
	if ui.PopupOpen(id) {
		ui.ClosePopup(id)
	}
	if ui.Focus() == id || ui.Focus() == core.IDSeq(id, 1) {
		ui.CancelFocus()
	}
}

func (p *Panel) resetToolPopups(ui *core.Context) {
	if !p.resetTools {
		return
	}
	p.resetTools = false
	for _, n := range []int{801, 816, 817, 820, 822, 841, 843, 850, 854, 855, 856, 857, 858, 859} {
		p.dismissTool(ui, n)
	}
}

type toolMenu struct {
	scroll   float32
	selected string
}

type toolCommand struct {
	id      string
	item    widgets.Item
	divider bool
}

func (p *Panel) toolCommands(reg *command.Registry, script bool) []toolCommand {
	var rows []toolCommand
	group := func(keys ...string) {
		divider := len(rows) > 0
		for _, k := range keys {
			d, ok := reg.Get(k)
			if !ok {
				continue
			}
			item := widgets.Item{Label: d.Title(), Shortcut: reg.Shortcut(k), Icon: d.Icon, Enabled: reg.Enabled(k), Checked: d.Checked != nil && d.Checked(), Tip: d.TipText(), KeepOpen: true}
			rows = append(rows, toolCommand{id: k, item: item, divider: divider})
			divider = false
		}
	}
	if !script && p.assetSource() && !context.IsTestFixture(p.doc.Path) {
		group(CommandDependencies, "code.asset_references", CommandExportAsset)
		group(CommandProblems, "file.export", CommandGuide)
		return rows
	}
	if reg.Enabled(CommandStopScenario) {
		group(CommandStopScenario)
	}
	if s := p.host.debug.session; s != nil && (script || p.doc.Path == playCoveragePreview && s.Waiting()) {
		switch {
		case s.Waiting():
			group(debugActions...)
		case s.Running:
			group(pauseScript, "code.cancel_step")
		default:
			group(command.PlayStart)
		}
		if script {
			group(togglePoint, editPointSettings, switchPoint, "code.breakpoints", CommandStopFilter, breakOnFault)
		}
		if s.Waiting() {
			group("code.call_stack", "code.locals", "code.show_owner", "code.loaded_source", "code.watch_selection", "code.pin_watch")
		}
	}
	if !script && context.IsTestFixture(p.doc.Path) {
		group(CommandScenarioPlan)
	}
	if !script && context.IsScenario(p.doc.Path) {
		if reg.Enabled(CommandReviewRecording) {
			group(CommandReviewRecording)
		}
		group(CommandDebugScenario, CommandDebugRecording, CommandRenderScenario, CommandProfileScenario, command.WindowPrefix+workspace.Profiler)
	}
	if reg.Enabled(CommandTestResults) {
		group(CommandTestResults)
	}
	group(CommandTestFile, "play.run_tests", CommandCreateTest)
	group(CommandPlayPosition, CommandPlayCoverage, CommandTraceTicks, CommandSaveTape, CommandOpenTape, CommandCompareTape)
	if script {
		group(recordCalls, command.WindowPrefix+workspace.Profiler, CommandDependencies, "code.asset_references", CommandExportAsset)
	}
	group(CommandProblems, "help.crash_reports", "file.project_settings", "file.export", CommandGuide)
	return rows
}

func (m *toolMenu) menu(ui *core.Context, id core.ID, rows []toolCommand) string {
	th := &ui.Theme
	row := th.RowHeight + th.Spacing
	h := min(row*float32(len(rows)), max(row, ui.Size().Y-2*th.Padding))
	box := ui.Cursor().Next(h)
	idx := -1
	for i, r := range rows {
		if r.item.Enabled && r.id == m.selected {
			idx = i
		}
	}
	dir := 0
	switch {
	case ui.KeyPressed(input.KeyHome):
		idx, dir = -1, 1
	case ui.KeyPressed(input.KeyEnd):
		idx, dir = len(rows), -1
	case ui.KeyRepeated(input.KeyUp):
		dir = -1
	case ui.KeyRepeated(input.KeyDown):
		dir = 1
	}
	if dir != 0 {
		if idx < 0 && dir < 0 {
			idx = len(rows)
		}
		for i := idx + dir; i >= 0 && i < len(rows); i += dir {
			if rows[i].item.Enabled {
				m.selected = rows[i].id
				widgets.EnsureVisible(&m.scroll, i, row, h)
				break
			}
		}
	} else if ui.MouseDelta() != (mathx.Vec2{}) {
		m.selected = ""
	}
	var chosen string
	if dir == 0 && m.selected != "" && idx >= 0 && idx < len(rows) && (ui.KeyPressed(input.KeyEnter) || ui.KeyPressed(input.KeyKPEnter)) {
		chosen = rows[idx].id
	}
	widgets.VirtualList(ui, core.IDSeq(id, 1), box, len(rows), row, &m.scroll, func(i int, r mathx.Rect) {
		entry := rows[i]
		if entry.divider {
			ui.Rect(mathx.Rect{X: r.X, Y: r.Y - th.Spacing/2, W: r.W, H: 1}, th.Border)
		}
		r.H = th.RowHeight
		if entry.id == m.selected && entry.item.Enabled {
			ui.RoundRect(r, th.Radius.Menu, th.Selection)
		}
		item := entry.item
		full := item.Label
		width := r.W - 34
		if item.Shortcut != "" {
			cost := ui.TextSize(item.Shortcut).X + 24
			if width-cost < 80 {
				item.Shortcut = ""
			} else {
				width -= cost
			}
		}
		item.Label = widgets.Elide(ui, item.Label, width)
		if item.Label != full || item.Shortcut != entry.item.Shortcut {
			item.Tip = full + "  " + entry.item.Shortcut
			if entry.item.Tip != "" {
				item.Tip += "\n" + entry.item.Tip
			}
		}
		ui.PushID(entry.id)
		ui.PushCursor(core.Cursor{X: r.X, Y: r.Y, W: r.W, RowH: r.H})
		if widgets.Entry(ui, item) {
			chosen = entry.id
		}
		ui.PopCursor()
		ui.PopID()
	})
	return chosen
}
