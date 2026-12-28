package scripteditor

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type pointDrag struct {
	id                   core.ID
	source               debugger.Position
	generation, revision uint64
}

func (p *Panel) pointGesture(ui *core.Context, id core.ID, r mathx.Rect, pos debugger.Position, hover bool) {
	session := p.host.debug.session
	d := &p.debug.drag
	if ui.Pressed(id, r) {
		*d = pointDrag{id: id, source: pos, generation: session.Generation, revision: p.doc.Code.Rev()}
		p.host.active = p
	}
	if d.id == 0 {
		return
	}
	current := d.generation == session.Generation && d.revision == p.doc.Code.Rev()
	held := ui.MouseDown(input.MouseLeft) || ui.MouseReleased(input.MouseLeft)
	if !current || !held || ui.Active() != d.id || ui.KeyPressed(input.KeyEscape) {
		*d = pointDrag{}
		return
	}
	if !hover {
		return
	}
	if d.id != id {
		if session.PointIndex(d.source) < 0 {
			return
		}
		ui.Rect(mathx.Rect{X: r.X, Y: r.Y, W: r.W, H: 2}, ui.Theme.Accent)
	}
	if !ui.MouseReleased(input.MouseLeft) {
		return
	}
	src := d.source
	*d = pointDrag{}
	ui.ReleaseMouse()
	if src == pos {
		session.ToggleSource(pos, p.documentHash())
	} else if err := session.MovePointSource(src, pos.Line, p.documentHash()); err != nil {
		p.flash(ui.Time, i18n.Tr("editor.scripteditor.point_occupied", "Cannot move the breakpoint. Check the destination line."))
	}
}

func breakpointLabel(b debugger.Breakpoint, loaded bool) string {
	switch {
	case b.Disabled:
		return i18n.Tr("editor.scripteditor.breakpoint_disabled", "Breakpoint disabled")
	case !loaded:
		return i18n.Tr("editor.scripteditor.breakpoint_pending", "Waiting for scripts")
	case b.AwaitingSource:
		return i18n.Tr("editor.scripteditor.breakpoint_draft", "Waiting for this version of the script")
	case !b.Bound && b.Anchor != [32]byte{}:
		return i18n.Tr("editor.scripteditor.breakpoint_uncertain", "No unique match in the loaded source")
	case !b.Bound:
		return i18n.Tr("editor.scripteditor.breakpoint_unbound", "No executable statement on this line")
	case b.Moved:
		return i18n.Tr("editor.scripteditor.breakpoint_moved", "Breakpoint moved with the statement")
	case b.Log != "":
		return i18n.Tr("editor.scripteditor.logpoint", "Logpoint")
	}
	return i18n.Tr("editor.scripteditor.breakpoint_active", "Breakpoint")
}

func (p *Panel) debugHeader(ui *core.Context, bar mathx.Rect, right float32) float32 {
	s := p.host.debug.session
	id := core.IDSeq(p.fid, 820)
	if s == nil || path.Ext(p.doc.Path) != ".aes" || (bar.W < 160 && !p.debug.list && !ui.PopupOpen(id)) {
		return right
	}
	if bar.W >= 160 {
		right = p.recordButton(ui, bar, right)
	}
	button := mathx.Rect{X: bar.X, Y: bar.Y}
	click := false
	if bar.W >= 160 {
		button = mathx.Rect{X: right - bar.H, Y: bar.Y + 1, W: bar.H - 2, H: bar.H - 2}
		click = widgets.IconButtonRect(ui, id, button, "panel.watch")
		widgets.Tooltip(ui, id, i18n.Tr("editor.scripteditor.breakpoints", "Breakpoints"))
		right = button.X - 4
	}
	if click || p.debug.list {
		p.debug.list = false
		p.debug.search = ""
		p.debug.pointRow, p.debug.scroll = 0, 0
		p.openSearch(ui, id, button)
		if enterKey(ui) {
			return right
		}
	}
	if p.beginSearch(ui, id, 360) {
		p.breakpointList(ui, id)
		ui.EndPopup()
	}
	return right
}

func (p *Panel) breakpointList(ui *core.Context, id core.ID) {
	s := p.host.debug.session
	widgets.Label(ui, i18n.Tr("editor.scripteditor.breakpoints", "Breakpoints"))
	if widgets.SearchField(ui, core.IDSeq(id, 1), ui.Cursor().Next(0), &p.debug.search) {
		p.debug.pointRow, p.debug.scroll = 0, 0
	}
	type item struct {
		pos  debugger.Position
		text string
	}
	items := make([]item, 0, len(s.Points))
	q := strings.ToLower(strings.TrimSpace(p.debug.search))
	for _, b := range s.Points {
		title := fmt.Sprintf("%s:%d", b.File, b.Line)
		if b.Column != 0 {
			title += fmt.Sprintf(":%d", b.Column)
		}
		title += " · " + breakpointLabel(b, s.HasSymbols())
		if q == "" || strings.Contains(strings.ToLower(title+" "+b.Condition+" "+b.Log), q) {
			items = append(items, item{b.Position, title})
		}
	}
	slices.SortFunc(items, func(a, b item) int {
		if c := strings.Compare(a.pos.File, b.pos.File); c != 0 {
			return c
		}
		if a.pos.Line != b.pos.Line {
			return a.pos.Line - b.pos.Line
		}
		return a.pos.Column - b.pos.Column
	})
	if len(items) == 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.no_breakpoints", "No matching breakpoints"))
		return
	}
	row := ui.Theme.RowHeight
	box := ui.Cursor().Next(min(row*float32(min(9, len(items))), max(row, ui.Size().Y-4*row)))
	moveListCursor(ui, &p.debug.pointRow, &p.debug.scroll, len(items), row, box.H)
	jump := func(pos debugger.Position) {
		p.host.Goto(context.At(pos.File, pos.Line, max(1, pos.Column)))
		ui.ClosePopup(id)
		ui.CancelFocus()
	}
	if enterKey(ui) {
		jump(items[p.debug.pointRow].pos)
		return
	}
	widgets.VirtualList(ui, core.IDSeq(id, 2), box, len(items), row, &p.debug.scroll, func(i int, r mathx.Rect) {
		it := items[i]
		wid := core.IDSeq(id, 10+i)
		if ui.Clicked(wid, r) {
			jump(it.pos)
		}
		if ui.Hot() == wid || p.debug.pointRow == i {
			ui.Rect(r, ui.Theme.WidgetHot)
		}
		ui.TextIn(r, widgets.Elide(ui, it.text, r.W), ui.Theme.Text, core.AlignLeft)
		widgets.Tooltip(ui, wid, it.text)
	})
}

func (p *Panel) editPoint(ui *core.Context, menu core.ID) {
	s := p.host.debug.session
	indices := []int{}
	columns := []string{}
	for i, b := range s.Points {
		if b.File != p.doc.Path || b.Line != p.debug.menuLine {
			continue
		}
		indices = append(indices, i)
		columns = append(columns, fmt.Sprintf("%d:%d · %s", b.Line, max(1, b.Column), breakpointLabel(b, s.HasSymbols())))
	}
	if len(indices) == 0 {
		return
	}
	selected := min(p.debug.menuPoint, len(indices)-1)
	if len(indices) > 1 {
		widgets.Combo(ui, core.IDSeq(menu, 1), ui.Cursor().Next(0), &selected, columns, false)
	}
	p.debug.menuPoint = selected
	idx := indices[selected]
	b := s.Points[idx]
	key := core.IDSeq(menu, 100+idx)
	editing := ui.Focus()
	enabled := !b.Disabled
	changed := widgets.Checkbox(ui, i18n.Tr("editor.scripteditor.breakpoint_enabled", "Breakpoint enabled"), &enabled)
	b.Disabled = !enabled
	field := func(label string) mathx.Rect {
		row := ui.Cursor().Next(0)
		width := row.W * 0.42
		ui.TextIn(mathx.Rect{X: row.X, Y: row.Y, W: width, H: row.H}, label, ui.Theme.TextDim, core.AlignLeft)
		row.X += width
		row.W -= width
		return row
	}
	every := int64(max(1, b.Every))
	if widgets.DragInt64(ui, core.IDSeq(key, 2), field(i18n.Tr("editor.scripteditor.every_hit", "Every N hits")), &every, widgets.NumberOpts{Min: 1, Max: 1 << 30, HasMin: true, HasMax: true, Speed: 0.25}).Changed {
		b.Every = uint64(every)
		changed = true
	}
	edit := func(n int, title string, value *string) {
		a, c := widgets.TextFieldRect(ui, core.IDSeq(key, n), field(title), value, true)
		changed = changed || a || c
	}
	edit(3, i18n.Tr("editor.scripteditor.condition", "Condition"), &b.Condition)
	edit(4, i18n.Tr("editor.scripteditor.log_template", "Log {expr}"), &b.Log)
	if changed {
		if err := s.Configure(idx, b); err != nil {
			p.flash(ui.Time, err.Error())
		}
	}
	for n := 2; n <= 4; n++ {
		id := core.IDSeq(key, n)
		if editing == id && enterKey(ui) {
			ui.ClosePopup(menu)
			ui.CancelFocus()
			p.wantFocus = true
			return
		}
		if ui.Focus() != id {
			continue
		}
		if ui.KeyPressed(input.KeyTab) {
			if ui.Mods().Has(input.ModShift) {
				n = 2 + (n-2+2)%3
			} else {
				n = 2 + (n-2+1)%3
			}
			id = core.IDSeq(key, n)
			ui.SetFocus(id)
			text := []string{fmt.Sprint(every), b.Condition, b.Log}[n-2]
			ui.EditBuffer(id, text).SelectAll()
		}
		p.debug.pointFocus = id
		break
	}
	widgets.LabelDim(ui, fmt.Sprintf("%s · %d", breakpointLabel(b, s.HasSymbols()), b.Hits))
	widgets.Separator(ui)
}

func (p *Panel) waitRow(ui *core.Context, r mathx.Rect) float32 {
	s := p.host.debug.session
	id := core.IDSeq(p.fid, 843)
	if !s.CanCancelStep() || r.H < 3*ui.Theme.RowHeight {
		if ui.PopupOpen(id) {
			ui.ClosePopup(id)
		}
		return 0
	}
	r.H = ui.Theme.RowHeight
	ui.Rect(r, ui.Theme.Header)
	label := i18n.Tr("editor.scripteditor.cancel_step", "Cancel step")
	button := r
	button.W = min(ui.TextSize(label).X+16, r.W*0.5)
	button.X += r.W - button.W
	r.W -= button.W
	if f := s.Suspended(); f != nil {
		title := fmt.Sprintf("%s · %s · %s:%d", s.PendingStep(), f.Function, path.Base(f.File), f.Line)
		if widgets.ButtonRect(ui, id, r, widgets.Elide(ui, title, r.W-12)) {
			p.debug.waitScroll = 0
			ui.OpenPopup(id, mathx.Vec2{X: r.X, Y: r.Y + r.H})
		}
		widgets.Tooltip(ui, id, title)
		if ui.BeginPopup(id, min(360, ui.Size().X)) {
			p.pendingLocals(ui, id, f)
			ui.EndPopup()
		}
	} else {
		ui.TextIn(r, widgets.Elide(ui, s.PendingStep(), r.W), ui.Theme.Warn, core.AlignLeft)
	}
	if widgets.ButtonRect(ui, core.IDSeq(p.fid, 821), button, label) {
		s.CancelStep()
	}
	return r.H
}

func (p *Panel) pendingLocals(ui *core.Context, id core.ID, f *debugger.Frame) {
	widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.saved_locals", "Saved at yield"))
	title := fmt.Sprintf("%s · %s:%d:%d", f.Function, path.Base(f.File), f.Line, f.Point.Column)
	if widgets.ButtonRect(ui, core.IDSeq(id, 1), ui.Cursor().Next(0), widgets.Elide(ui, title, 328)) {
		p.host.Goto(context.At(f.File, f.Line, max(1, f.Point.Column)))
		ui.ClosePopup(id)
	}
	if len(f.Variables) == 0 {
		return
	}
	row := ui.Theme.RowHeight
	widgets.VirtualList(ui, core.IDSeq(id, 2), ui.Cursor().Next(row*float32(min(8, len(f.Variables)))), len(f.Variables), row, &p.debug.waitScroll, func(i int, r mathx.Rect) {
		v := f.Variables[i]
		label := v.Name + " · " + v.Type + " = " + v.Text
		ui.TextIn(r, widgets.Elide(ui, label, r.W), ui.Theme.Text, core.AlignLeft)
		wid := core.IDSeq(id, 3+i)
		if ui.RightClicked(wid, r) && ui.Clipboard != nil {
			ui.Clipboard.SetText(label)
		}
		widgets.Tooltip(ui, wid, label)
	})
}
