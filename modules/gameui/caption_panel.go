package gameui

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/uidoc"
)

// The topmost visible caption label supplies a safe frame. Losing the screen keeps the default captions available.
func (h *Host) captionPanel(player, region int, area mathx.Rect) (mathx.Rect, uidoc.Style, bool) {
	for i := len(h.order) - 1; i >= 0; i-- {
		s, ok := h.arena.Get(h.order[i])
		if !ok || int(s.root.Player) != player || s.scale <= 0 || s.template == nil || s.err != nil || s.modal() >= 0 {
			continue
		}
		index := s.captionLabels[region] - 1
		if uint(index) >= uint(len(s.boxes)) || !s.boxes[index].Visible {
			continue
		}
		r := s.boxes[index].Clip
		scale := s.scale / max(1, h.surface.Density)
		x, y := max(area.X, r.X*scale), max(area.Y, r.Y*scale)
		end := min(area.X+area.W, (r.X+r.W)*scale)
		bottom := min(area.Y+area.H, (r.Y+r.H)*scale)
		st := s.template.Items[index].Style(0, nil)
		st.FontSize *= scale
		if end-x < 64 || bottom-y < max(32, st.FontSize*1.5) {
			continue
		}
		return mathx.Rect{X: x, Y: y, W: end - x, H: bottom - y}, st, true
	}
	return area, uidoc.Style{}, false
}

func (h *Host) captionTheme(st uidoc.Style, a CaptionStyle) CaptionStyle {
	standard := func(name string) bool {
		return h.settings == nil || h.settings.Source(h.settings.Key(name)) == settings.LayerDefault
	}
	if standard(h.accessKeys.Size) {
		a.Size = mathx.Clamp(st.FontSize, 10, 128)
	}
	if !h.contrast {
		if standard(h.accessKeys.Ink) && st.Ink.A > 0 {
			a.Ink = st.Ink
		}
		if standard(h.accessKeys.Background) && standard(h.accessKeys.Opacity) && st.Fill.A > 0 {
			a.Background = st.Fill
		}
	}
	return a
}
