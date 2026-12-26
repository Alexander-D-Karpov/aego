package scripteditor

import (
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

// sourceHint follows the live asset and UI language without replacing other Code notes.
func (p *Panel) sourceHint() string {
	if p.doc == nil || p.host == nil || p.host.d.Docs == nil || p.host.docs() == nil {
		return ""
	}
	for _, d := range p.host.docs().AssetDocuments() {
		if d.Source == p.doc && d.SourceHint.En != "" {
			return d.SourceHint.String()
		}
	}
	return ""
}

// drawSourceHint wraps the explanation, preserving a text row and tooltip when space is tight.
func (p *Panel) drawSourceHint(ui *core.Context, area mathx.Rect) float32 {
	hint := p.sourceHint()
	pad, row := ui.Theme.Padding, ui.Theme.RowHeight
	width := area.W - 2*pad
	if hint == "" || width <= 0 || width < ui.TextSize("…").X || row <= 0 || area.H < row+2*pad {
		return 0
	}
	lines := widgets.WrapLines(ui, hint, width)
	count := min(len(lines), int((area.H-2*pad)/row))
	if count == 0 {
		return 0
	}
	height := float32(count)*row + 2*pad
	r := mathx.Rect{X: area.X, Y: area.Y, W: area.W, H: height}
	ui.Rect(r, ui.Theme.PanelAlt)
	ui.PushClip(mathx.Rect{X: r.X + pad, Y: r.Y, W: width, H: r.H})
	for i := 0; i < count; i++ {
		line := lines[i]
		if i == count-1 && count < len(lines) {
			for line != "" && ui.TextSize(line+"…").X > width {
				_, n := utf8.DecodeLastRuneInString(line)
				line = line[:len(line)-n]
			}
			line = strings.TrimRight(line, " ") + "…"
		}
		lineRect := mathx.Rect{X: r.X + pad, Y: r.Y + pad + float32(i)*row, W: width, H: row}
		ui.Text(line, mathx.Vec2{X: lineRect.X, Y: ui.TextY(lineRect)}, ui.Theme.TextDim)
	}
	ui.PopClip()
	if count < len(lines) {
		id := core.IDSeq(p.fid, 5)
		ui.MouseOver(id, r)
		widgets.Tooltip(ui, id, hint)
	}
	return height
}
