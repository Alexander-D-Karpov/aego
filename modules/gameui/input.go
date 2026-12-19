package gameui

import (
	"aego/contracts/inputactions"
	"aego/core/mathx"
	raw "aego/platform/input"
)

func (s *screen) button(i int) bool {
	w := &s.boxes[i]
	return s.template.Items[i].Element.Kind == "button" && w.Enabled && w.Visible && w.Clip.W > 0 && w.Clip.H > 0
}

func (s *screen) at(key slot, index int) target {
	return target{slot: key, index: index, key: s.template.Items[index].Key}
}

func (h *Host) hit(player int, pos mathx.Vec2) target {
	for i := len(h.order) - 1; i >= 0; i-- {
		key := h.order[i]
		s, _ := h.arena.Get(key)
		if s.scale <= 0 || s.root.Player >= 0 && int(s.root.Player) != player {
			continue
		}
		local, inside := s.viewport.Pointer(pos)
		if !inside {
			continue
		}
		for j := len(s.boxes) - 1; j >= 0; j-- {
			if s.button(j) && s.boxes[j].Clip.Contains(local) {
				return s.at(key, j)
			}
		}
	}
	return target{}
}

func (h *Host) next(player int, from target, delta int) target {
	for i := len(h.order) - 1; i >= 0; i-- {
		key := h.order[i]
		s, _ := h.arena.Get(key)
		if s.scale <= 0 || s.root.Player >= 0 && int(s.root.Player) != player {
			continue
		}
		count := len(s.boxes)
		start := -1
		if key == from.slot && from.index < count {
			start = from.index
			if delta > 0 {
				p := &s.template.Items[start]
				if !p.Element.FocusNext.IsZero() {
					for j, item := range s.template.Items {
						if item.Element.ID == p.Element.FocusNext && item.Namespace == p.Namespace && s.button(j) {
							return s.at(key, j)
						}
					}
				}
			}
		}
		if start < 0 && delta < 0 {
			start = 0
		}
		for j := 1; j <= count; j++ {
			idx := (start + delta*j + count) % count
			if s.button(idx) {
				return s.at(key, idx)
			}
		}
	}
	return target{}
}

func (h *Host) Route(player int, keyboard bool, pads uint8, in *raw.State, claims inputactions.Claims) {
	if uint(player) >= uint(len(h.inputs)) || in == nil {
		return
	}
	p := &h.inputs[player]
	if len(h.order) == 0 && *p == (playerState{}) {
		return
	}
	if s, ok := h.resolve(p.focus); !ok || !s.button(p.focus.index) || s.root.Player >= 0 && int(s.root.Player) != player {
		p.focus = h.next(player, target{}, 1)
	}
	if keyboard {
		if delta := in.Wheel(); delta != (mathx.Vec2{}) && h.scrollAt(player, in.MousePos(), delta.Scale(-36)) {
			claims.Wheel()
		}
		p.hover = h.hit(player, in.MousePos())
		if !p.capture.slot.IsZero() {
			if s, ok := h.resolve(p.capture); !ok || !s.button(p.capture.index) {
				p.capture = target{}
			}
		}
		if in.ButtonPressed(raw.MouseLeft) && !p.hover.slot.IsZero() {
			p.pointerOwned = true
			p.capture, p.focus = p.hover, p.hover
		}
		if p.pointerOwned {
			claims.Mouse(raw.MouseLeft)
			if in.ButtonReleased(raw.MouseLeft) || !in.ButtonDown(raw.MouseLeft) {
				if in.ButtonReleased(raw.MouseLeft) && p.capture == p.hover && !p.capture.slot.IsZero() {
					h.activate(p.capture, player)
				}
				p.pointerOwned = false
				p.capture = target{}
			}
		}
		for i, k := range [...]raw.Scancode{raw.KeyTab, raw.KeyDown, raw.KeyUp, raw.KeyEnter} {
			if in.KeyPressed(k) && !p.focus.slot.IsZero() {
				p.keys[i] = true
				switch k {
				case raw.KeyEnter:
					h.activate(p.focus, player)
				case raw.KeyUp:
					p.focus = h.next(player, p.focus, -1)
				default:
					p.focus = h.next(player, p.focus, 1)
				}
			}
			if p.keys[i] {
				claims.Key(k)
				p.keys[i] = in.KeyDown(k)
			}
		}
	}
	for i := 0; i < raw.MaxPads; i++ {
		if pads&(1<<i) == 0 {
			continue
		}
		if in.PadPressed(i, raw.PadA) && !p.focus.slot.IsZero() {
			p.pads[i] = true
			h.activate(p.focus, player)
		}
		if p.pads[i] {
			claims.Pad(i, raw.PadA)
			p.pads[i] = in.PadDown(i, raw.PadA)
		}
	}
}

func (h *Host) scrollAt(player int, at, delta mathx.Vec2) bool {
	for i := len(h.order) - 1; i >= 0; i-- {
		s, _ := h.arena.Get(h.order[i])
		if s.scale <= 0 || s.root.Player >= 0 && int(s.root.Player) != player {
			continue
		}
		local, ok := s.viewport.Pointer(at)
		if !ok {
			continue
		}
		for j := len(s.boxes) - 1; j >= 0; j-- {
			w := &s.boxes[j]
			if !w.Visible || !w.Enabled || !w.Clip.Contains(local) {
				continue
			}
			for ; j >= 0; j = s.template.Items[j].Parent {
				l := &s.template.Items[j].Element.Layout
				if l.Flow != "scroll" && l.Overflow != "scroll" {
					continue
				}
				w = &s.boxes[j]
				dx, dy := max(0, w.Extent.X-w.Bounds.W), max(0, w.Extent.Y-w.Bounds.H)
				step := delta
				if dy == 0 && step.X == 0 {
					step.X = step.Y
				}
				offset := mathx.Vec2{X: max(0, min(dx, w.Scroll.X+step.X)), Y: max(0, min(dy, w.Scroll.Y+step.Y))}
				if offset != w.Scroll {
					s.state[j].scroll = offset
					s.layoutDirty = true
					h.layout(h.surface.Width, h.surface.Height)
					return true
				}
			}
			break
		}
	}
	return false
}
