package gameui

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/render/view"
)

// Project once per visible model with the same 2D cameras as the current draw.
func (h *Host) placeWorldNotices(views []view.View, order func(int) int32) {
	var shown [5]int
	for k := len(h.order) - 1; k >= 0; k-- {
		s, ok := h.arena.Get(h.order[k])
		if !ok || s.scale <= 0 || s.template == nil || len(s.notices) == 0 {
			continue
		}
		seat := s.root.Player + 1
		if uint(seat) >= uint(len(shown)) {
			continue
		}
		var pos mathx.Vec2
		var resolved, visible bool
		for _, i := range s.notices {
			if !s.template.Items[i].Element.Appearance.WorldAnchor {
				continue
			}
			b := &s.boxes[i]
			b.Clip = mathx.Rect{}
			if !b.Visible || shown[seat] >= maxCaptions {
				continue
			}
			if !resolved {
				resolved = true
				model := s.modelNode(h.scene)
				if h.scene.IsAlive(model) && h.scene.EffectiveEnabled(model) {
					pos, visible = projectNotice(views, order, s.viewport.Output, h.scene.WorldPosition(model))
					pos = pos.Scale(1 / s.scale)
				}
			}
			if !visible {
				continue
			}
			safe := s.viewport.Safe
			box := b.Bounds
			if safe.W <= 0 || safe.H <= 0 || box.W <= 0 || box.H <= 0 {
				continue
			}
			box.X = mathx.Clamp(pos.X-box.W/2, safe.X, safe.X+max(0, safe.W-box.W))
			gap := s.template.Items[i].Element.Control.Gap
			box.Y = pos.Y - box.H - gap
			if box.Y < safe.Y {
				box.Y = pos.Y + gap
			}
			box.Y = mathx.Clamp(box.Y, safe.Y, safe.Y+max(0, safe.H-box.H))
			b.Bounds = box
			b.Clip = mathx.Rect{X: box.X, Y: box.Y, W: min(safe.W, box.W), H: min(safe.H, box.H)}
			shown[seat]++
		}
	}
}

func projectNotice(views []view.View, order func(int) int32, output mathx.Rect, world mathx.Vec2) (mathx.Vec2, bool) {
	var p mathx.Vec2
	winner := -1
	for i := range views {
		v := &views[i]
		if v.Is3D() || winner >= 0 && order(i) < order(winner) {
			continue
		}
		vp := v.LetterboxViewport()
		if !output.Contains(vp.Center()) {
			continue
		}
		pixel := v.WorldToScreen(world)
		if vp.Contains(pixel) && output.Contains(pixel) {
			winner = i
			p = pixel
		}
	}
	return p, winner >= 0
}
