package gameui

import (
	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/mathx"
	raw "go.akarpov.ru/aego/platform/input"
)

func (h *Host) cancelGesture(player int) {
	p := &h.inputs[player]
	if s, ok := h.resolve(p.capture); ok && s.template.Items[p.capture.index].Element.Kind == "slider" {
		s.state[p.capture.index].value = p.original
	}
	p.drag = drag{}
	p.capture = target{}
	p.scrolling, p.repeatFired = false, false
	p.held = 0
}

func (h *Host) pointer(player int, in *raw.State, claims inputactions.Claims, dt float32) {
	p := &h.inputs[player]
	id, touch, cancelled := in.Pointer()
	pos := in.MousePos()
	if in.ButtonReleased(raw.MouseLeft) {
		pos = in.ReleasePos()
	}
	if in.MouseDelta() != (mathx.Vec2{}) || in.ButtonPressed(raw.MouseLeft) {
		p.fromKeys = false
	}
	if cancelled || p.pointerOwned && id != p.pointerID {
		h.cancelGesture(player)
	}
	p.hover = target{}
	if !p.fromKeys || p.pointerOwned {
		p.hover = h.hit(player, pos)
	}
	if delta := in.Wheel(); delta != (mathx.Vec2{}) && h.scrollAt(player, pos, delta.Scale(-36)) {
		claims.Wheel()
	}
	if !cancelled && in.ButtonPressed(raw.MouseLeft) && !p.pointerOwned {
		down := h.hit(player, in.PressPos())
		p.pointerID, p.touch = id, touch
		p.held, p.repeatFired, p.scrolling = 0, false, false
		switch {
		case !p.dropdown.slot.IsZero() && down != p.dropdown:
			h.fold(player)
			p.pointerOwned = true
		case down.slot.IsZero():
			h.stopEdit(p.focus, false)
			if m := h.modal(player); !m.slot.IsZero() {
				p.pointerOwned = true
				if s, ok := h.resolve(m); ok && s.template.Items[m.index].Element.Kind == "popup" {
					local, _ := s.viewport.Pointer(pos)
					if !s.boxes[m.index].Clip.Contains(local) {
						h.dismiss(player)
					}
				}
			}
		default:
			p.pointerOwned = true
			if s, ok := h.resolve(down); ok && s.boxes[down.index].Enabled {
				if !h.notify(down, player, Press) {
					break
				}
				if p.focus != down {
					h.stopEdit(p.focus, false)
				}
				if s.eligible(down.index, true) {
					p.focus = down
				}
				p.capture = down
				p.press, _ = s.viewport.Pointer(in.PressPos())
				p.previous = p.press
				p.original = s.state[down.index].value
				if s.template.Items[down.index].Element.Kind == "textInput" && p.focus == down {
					if !s.state[down.index].editing {
						h.editInput(down, player, false)
					}
					h.placeCaret(s, down.index, p.press, true)
				}
			}
		}
	}
	if !p.pointerOwned {
		return
	}
	claims.Mouse(raw.MouseLeft)
	released := in.ButtonReleased(raw.MouseLeft)
	if !released && !in.ButtonDown(raw.MouseLeft) {
		h.cancelGesture(player)
		p.pointerOwned = false
		return
	}
	t := p.capture
	if s, ok := h.resolve(t); ok {
		i := t.index
		local, _ := s.viewport.Pointer(pos)
		e := &s.template.Items[i].Element
		b := s.boxes[i]
		p.held += dt
		moved := local.Sub(p.press).LenSq() >= 36
		switch {
		case !b.Visible || !b.Enabled || !s.scoped(i):
			h.cancelGesture(player)
		case e.Kind == "textInput":
			if moved {
				h.placeCaret(s, i, local, false)
			}
		case e.Kind == "slider" && s.eligible(i, true):
			u := (local.X - b.Bounds.X) / b.Bounds.W
			c := &e.Control
			if c.Vertical {
				u = (local.Y - b.Bounds.Y) / b.Bounds.H
			}
			if c.Reverse {
				u = 1 - u
			}
			bounds := s.numeric(i)
			h.adjust(t, player, bounds.Min+min(1, max(0, u))*(bounds.Max-bounds.Min), false)
			if released && s.state[i].value != p.original {
				h.activate(t, player)
			}
		case e.Kind == "slot" && (moved || p.scrolling) && s.eligible(i, true):
			p.scrolling = true
			if p.drag.source.slot.IsZero() {
				h.pickOrDrop(t, player)
			}
			if released {
				if dst, valid := h.resolve(p.hover); valid && p.hover != t && dst.template.Items[p.hover.index].Element.Kind == "slot" && !p.drag.source.slot.IsZero() {
					h.pickOrDrop(p.hover, player)
				}
				p.drag = drag{}
			}
		case (p.touch || s.scrollable(i)) && (moved || p.scrolling) && s.canScroll(i):
			p.scrolling = true
			h.scroll(s, i, p.previous.Sub(local))
		case p.hover == t && e.Control.Repeat && p.held >= .4:
			p.held -= .1
			p.repeatFired = true
			h.submit(player, t, &local)
		case released && p.hover == t && !p.repeatFired:
			if p.touch && (e.Control.Tooltip != "" || e.Control.TooltipKey != "") && p.held >= max(.55, e.Control.Delay) {
				p.tip = t
				p.tipTime = p.held
			} else {
				h.submit(player, t, &local)
			}
		}
		p.previous = local
	}
	if released {
		p.pointerOwned = false
		p.capture = target{}
		p.scrolling = false
		p.held = 0
	}
}

func (s *screen) canScroll(i int) bool {
	for ; i >= 0; i = s.template.Items[i].Parent {
		if s.scrollable(i) || s.template.Items[i].Element.Kind == "list" || s.template.Items[i].Element.Kind == "dropdown" && s.state[i].open {
			return true
		}
	}
	return false
}

func (h *Host) scrollAt(player int, at, delta mathx.Vec2) bool {
	t := h.hit(player, at)
	if s, ok := h.resolve(t); ok && s.boxes[t.index].Enabled {
		return h.scroll(s, t.index, delta)
	}
	return false
}

func (h *Host) scroll(s *screen, j int, delta mathx.Vec2) bool {
	for ; j >= 0; j = s.template.Items[j].Parent {
		e := &s.template.Items[j].Element
		if e.Kind == "list" || e.Kind == "dropdown" && s.state[j].open {
			v := &s.state[j]
			old := v.first
			v.scroll.Y = max(0, min(float32(max(0, len(v.options)-s.window(j)))*e.Control.RowHeight, v.scroll.Y+delta.Y))
			v.first = int(v.scroll.Y / e.Control.RowHeight)
			if v.first != old || v.scroll.Y != float32(v.first)*e.Control.RowHeight {
				return true
			}
		}
		if !s.scrollable(j) {
			continue
		}
		w := &s.boxes[j]
		dx, dy := max(0, w.Extent.X-w.Bounds.W), max(0, w.Extent.Y-w.Bounds.H)
		step := delta
		if dy == 0 && step.X == 0 {
			step.X = step.Y
		}
		offset := mathx.Vec2{X: max(0, min(dx, w.Scroll.X+step.X)), Y: max(0, min(dy, w.Scroll.Y+step.Y))}
		if offset != w.Scroll {
			s.state[j].scroll = offset
			s.layoutDirty = true
			h.arrange(h.surface.Width, h.surface.Height, s)
			return true
		}
	}
	return false
}
