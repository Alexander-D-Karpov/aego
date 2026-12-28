package scripteditor

import (
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func enterKey(ui *core.Context) bool {
	return ui.KeyPressed(input.KeyEnter) || ui.KeyPressed(input.KeyKPEnter)
}

func (p *Panel) openSearch(ui *core.Context, id core.ID, box mathx.Rect) {
	p.wantFocus = false
	ui.OpenPopup(id, mathx.Vec2{X: box.X, Y: box.Y + box.H})
	ui.SetFocus(core.IDSeq(id, 1))
}

func (p *Panel) beginSearch(ui *core.Context, id core.ID, width float32) bool {
	if ui.BeginPopup(id, min(ui.Size().X, width)) {
		return true
	}
	if ui.Focus() == core.IDSeq(id, 1) {
		ui.CancelFocus()
		p.wantFocus = ui.KeyPressed(input.KeyEscape)
	}
	return false
}

type codeSearch struct {
	query    string
	labels   []string
	matches  []int
	selected int
	scroll   float32
}

func (d *codeSearch) filter() {
	q := strings.ToLower(strings.TrimSpace(d.query))
	d.matches, d.selected, d.scroll = d.matches[:0], 0, 0
	for i, label := range d.labels {
		if q == "" || strings.Contains(strings.ToLower(label), q) {
			d.matches = append(d.matches, i)
		}
	}
}

func (d *codeSearch) list(ui *core.Context, id core.ID, reserved float32, results []context.TestStep, jump func(int)) {
	if widgets.SearchField(ui, core.IDSeq(id, 1), ui.Cursor().Next(0), &d.query) {
		d.filter()
	}
	count := len(d.matches)
	if count == 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.no_matches_for", "No matches for {query}", i18n.Str("query", d.query)))
		return
	}
	row := ui.Theme.RowHeight + 4
	box := ui.Cursor().Next(min(float32(min(count, 10))*row, max(row, ui.Size().Y-reserved*row)))
	moveListCursor(ui, &d.selected, &d.scroll, count, row, box.H)
	if enterKey(ui) {
		jump(d.matches[d.selected])
		return
	}
	widgets.VirtualList(ui, core.IDSeq(id, 2), box, count, row, &d.scroll, func(i int, r mathx.Rect) {
		index := d.matches[i]
		key := core.IDSeq(id, 10+index)
		if ui.Clicked(key, r) {
			d.selected = i
			jump(index)
		}
		if ui.Hot() == key || i == d.selected {
			ui.Rect(r, ui.Theme.WidgetHot)
		}
		if results != nil {
			drawStepStatus(ui, mathx.Rect{X: r.X, Y: r.Y, W: r.H, H: r.H}, results[index])
			r.X += r.H
			r.W = max(0, r.W-r.H)
		}
		label := d.labels[index]
		ui.TextIn(r, widgets.Elide(ui, label, max(0, r.W-8)), ui.Theme.Text, core.AlignLeft)
		widgets.Tooltip(ui, key, label)
	})
}

func moveListCursor(ui *core.Context, selected *int, scroll *float32, count int, row, height float32) {
	if count == 0 {
		return
	}
	move := 0
	if ui.KeyRepeated(input.KeyUp) {
		move = -1
	}
	if ui.KeyRepeated(input.KeyDown) {
		move = 1
	}
	if ui.KeyPressed(input.KeyHome) {
		move = -count
	}
	if ui.KeyPressed(input.KeyEnd) {
		move = count
	}
	if ui.KeyRepeated(input.KeyPageUp) {
		move = -max(1, int(height/row)-1)
	}
	if ui.KeyRepeated(input.KeyPageDown) {
		move = max(1, int(height/row)-1)
	}
	if move != 0 || *selected >= count {
		*selected = min(count-1, max(0, *selected+move))
		widgets.EnsureVisible(scroll, *selected, row, height)
	}
}
