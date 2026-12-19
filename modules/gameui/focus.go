package gameui

import (
	nav "aego/contracts/inputactions"
	"aego/core/mathx"
	"aego/format/uidoc"
)

func (s *screen) at(key slot, index int) target {
	return target{slot: key, index: index, key: s.template.Items[index].Key}
}

func (s *screen) button(i int) bool {
	return s.template.Items[i].Element.Kind == "button" && s.eligible(i, true)
}
func (s *screen) eligible(i int, visible bool) bool {
	b := &s.boxes[i]
	if !b.Enabled || !b.Visible || !s.template.Items[i].Element.Control.Focusable || !s.scoped(i) || b.Bounds.W <= 0 || b.Bounds.H <= 0 {
		return false
	}
	if b.Clip.W > 0 && b.Clip.H > 0 {
		return true
	}
	if !visible {
		for j := s.template.Items[i].Parent; j >= 0; j = s.template.Items[j].Parent {
			if s.scrollable(j) {
				return true
			}
		}
	}
	return false
}
func (s *screen) scrollable(i int) bool {
	l := &s.template.Items[i].Element.Layout
	return l.Flow == "scroll" || l.Overflow == "scroll"
}
func (h *Host) usable(player int, t target, visible bool) bool {
	s, ok := h.resolve(t)
	if !ok || s.root.Player >= 0 && int(s.root.Player) != player || !s.eligible(t.index, visible) {
		return false
	}
	modal := h.modal(player)
	return modal.slot.IsZero() || modal.slot == t.slot
}

func (s *screen) bring(i int) bool {
	offset := func(x, w, a, size float32) float32 {
		if x < a {
			return x - a
		}
		return max(0, min(x-a, x+w-a-size))
	}
	r := s.boxes[i].Bounds
	dirty := false
	for j := s.template.Items[i].Parent; j >= 0; j = s.template.Items[j].Parent {
		if !s.scrollable(j) {
			continue
		}
		v := s.boxes[j].Bounds
		d := mathx.Vec2{X: offset(r.X, r.W, v.X, v.W), Y: offset(r.Y, r.H, v.Y, v.H)}
		if d != (mathx.Vec2{}) {
			s.state[j].scroll = s.boxes[j].Scroll.Add(d)
			r.X -= d.X
			r.Y -= d.Y
			dirty = true
		}
	}
	s.layoutDirty = s.layoutDirty || dirty
	return dirty
}
func (h *Host) revealed(key slot, s *screen, i int) target {
	return h.candidate(true, key, s, i)
}

func (h *Host) candidate(reveal bool, key slot, s *screen, i int) target {
	if i < 0 || !s.eligible(i, false) {
		return target{}
	}
	if !reveal {
		return s.at(key, i)
	}
	if s.bring(i) {
		h.layout(h.surface.Width, h.surface.Height)
	}
	if !s.eligible(i, true) {
		return target{}
	}
	return s.at(key, i)
}

func (h *Host) next(player int, from target, delta int) target {
	return h.tabTarget(player, from, delta, true)
}
func (h *Host) tabTarget(player int, from target, delta int, reveal bool) target {
	modal := h.modal(player)
	for j := len(h.order) - 1; j >= 0; j-- {
		key := h.order[j]
		if !modal.slot.IsZero() && modal.slot != key {
			continue
		}
		s, _ := h.arena.Get(key)
		if s.scale <= 0 || s.root.Player >= 0 && int(s.root.Player) != player {
			continue
		}
		start := -1
		wrap := true
		if key == from.slot && from.index >= 0 && from.index < len(s.boxes) {
			start = from.index
			e := &s.template.Items[start].Element
			id := e.FocusNext
			if delta < 0 {
				id = e.Control.Previous
			}
			if t := h.candidate(reveal, key, s, s.locate(start, id)); !t.slot.IsZero() {
				return t
			}
			for i := start; i >= 0; i = s.template.Items[i].Parent {
				if s.template.Items[i].Element.Control.NoWrap {
					wrap = false
				}
			}
		}
		best, first := -1, -1
		before := func(a, b int) bool {
			x, y := s.template.Items[a].Element.Control.Order, s.template.Items[b].Element.Control.Order
			if x == y {
				return (a-b)*delta < 0
			}
			return (x-y)*delta < 0
		}
		for i := range s.boxes {
			if !s.eligible(i, false) {
				continue
			}
			if start < 0 && s.template.Items[i].Element.Control.Initial {
				if t := h.candidate(reveal, key, s, i); !t.slot.IsZero() {
					return t
				}
			}
			if first < 0 || before(i, first) {
				first = i
			}
			if start >= 0 && before(start, i) && (best < 0 || before(i, best)) {
				best = i
			}
		}
		if best < 0 {
			if !wrap && start >= 0 && s.eligible(start, true) {
				return from
			}
			best = first
		}
		if t := h.candidate(reveal, key, s, best); !t.slot.IsZero() {
			return t
		}
	}
	return target{}
}

func (h *Host) direction(t target, dir nav.Navigation) target {
	return h.arrowTarget(t, dir, true)
}
func (h *Host) arrowTarget(t target, dir nav.Navigation, reveal bool) target {
	s, ok := h.resolve(t)
	if !ok {
		return t
	}
	c := &s.template.Items[t.index].Element.Control
	left, right := c.Left, c.Right
	if s.boxes[t.index].Mirrored {
		left, right = right, left
	}
	id := [4]uidoc.ElementID{left, right, c.Up, c.Down}[dir-nav.Left]
	if dst := h.candidate(reveal, t.slot, s, s.locate(t.index, id)); !dst.slot.IsZero() {
		return dst
	}
	vertical, reverse := dir >= nav.Up, dir == nav.Left || dir == nav.Up
	var score uidoc.DirectionalScore
	best := -1
	for i := range s.boxes {
		if i == t.index || !s.eligible(i, false) {
			continue
		}
		rank, ok := uidoc.Score(s.boxes[t.index].Bounds, s.boxes[i].Bounds, vertical, reverse)
		if ok && (best < 0 || rank.Before(score)) {
			best, score = i, rank
		}
	}
	if dst := h.candidate(reveal, t.slot, s, best); !dst.slot.IsZero() {
		return dst
	}
	return t
}

func (h *Host) hit(player int, pos mathx.Vec2) target {
	p := &h.inputs[player]
	if s, ok := h.resolve(p.dropdown); ok {
		at, inside := s.viewport.Pointer(pos)
		if inside && s.optionsArea(p.dropdown.index).Contains(at) {
			return p.dropdown
		}
		return target{}
	}
	modal := h.modal(player)
	for i := len(h.order) - 1; i >= 0; i-- {
		key := h.order[i]
		if !modal.slot.IsZero() && key != modal.slot {
			continue
		}
		s, _ := h.arena.Get(key)
		if s.scale <= 0 || s.root.Player >= 0 && int(s.root.Player) != player {
			continue
		}
		local, inside := s.viewport.Pointer(pos)
		if !inside {
			continue
		}
		for j := len(s.boxes) - 1; j >= 0; j-- {
			b := &s.boxes[j]
			if !b.Visible || !b.Clip.Contains(local) || !s.scoped(j) {
				continue
			}
			c := &s.template.Items[j].Element.Control
			if c.Hit == "pass" {
				continue
			}
			if s.eligible(j, true) {
				return s.at(key, j)
			}
			if c.Hit == "block" || c.Focusable || s.scrollable(j) {
				return s.at(key, j)
			}
		}
	}
	return target{}
}
