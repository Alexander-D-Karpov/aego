package editor

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/ui/core"
)

func (v *graphView) mapRect(area mathx.Rect) mathx.Rect {
	if area.W < 270 || area.H < 218 {
		return mathx.Rect{}
	}
	lo, hi := v.extents()
	if hi.Sub(lo).X*v.zoom <= area.W && hi.Sub(lo).Y*v.zoom <= area.H &&
		v.center.Sub(lo.Add(hi).Scale(.5)).Len()*v.zoom < 10 {
		return mathx.Rect{}
	}
	w := min(165, area.W*.32)
	h := min(110, area.H*.25)
	return mathx.Rect{X: area.X + area.W - w - 7, Y: area.Y + area.H - h - 7, W: w, H: h}
}

func (v *graphView) overview(ui *core.Context, area, box mathx.Rect) {
	lo, hi := v.extents()
	scale := min((box.W-10)/(hi.X-lo.X), (box.H-10)/(hi.Y-lo.Y))
	offset := box.Center().Sub(lo.Add(hi).Scale(.5 * scale))
	ui.PushClip(box)
	defer ui.PopClip()
	ui.Rect(box, ui.Theme.Panel)
	for i := range v.cards {
		card := &v.cards[i]
		pos := card.pos.Scale(scale).Add(offset)
		color := ui.Theme.TextDim
		if v.isSelected(card.id) {
			color = ui.Theme.Accent
		}
		ui.Rect(mathx.Rect{X: pos.X, Y: pos.Y, W: max(2, cardWidth*scale), H: max(2, card.height()*scale)}, color)
	}
	if !v.dragging && ui.Pressed(ui.ID("overview"), box) {
		v.center = ui.Mouse().Sub(offset).Scale(1 / scale)
	}
	topLeft := offset.Add(v.center.Sub(mathx.V2(area.W, area.H).Scale(.5 / v.zoom)).Scale(scale))
	ui.Outline(mathx.Rect{X: topLeft.X, Y: topLeft.Y, W: area.W * scale / v.zoom, H: area.H * scale / v.zoom}, ui.Theme.Accent)
	ui.Outline(box, ui.Theme.Border)
}
