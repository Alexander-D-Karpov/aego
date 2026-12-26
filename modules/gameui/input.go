package gameui

import (
	nav "go.akarpov.ru/aego/contracts/inputactions"
	raw "go.akarpov.ru/aego/platform/input"
)

type navHold struct {
	active, claimed bool
	repeat          float32
}

func (h *Host) Route(player int, keyboard bool, pads uint8, in *raw.State, claims nav.Claims) {
	timing := &h.profile.Timing
	if timing.Enabled {
		defer timing.end(timing.begin(), &timing.Input)
	}
	if uint(player) >= uint(len(h.inputs)) || in == nil {
		return
	}
	if h.routePreferences(player, in, claims) {
		return
	}
	p := &h.inputs[player]
	if h.trace != nil {
		h.trace.keyboard[player] = keyboard
	}
	if len(h.order) == 0 && *p == (playerState{}) {
		return
	}
	before := p.focus
	dt := min(.1, max(0, h.surface.Seconds))
	connected := uint8(0)
	for i := 0; i < raw.MaxPads; i++ {
		if in.PadConnected(i) {
			connected |= 1 << i
		}
	}
	if p.pads&^(pads&connected) != 0 {
		h.cancelGesture(player)
		h.fold(player)
	}
	p.pads = connected & pads
	if !h.usable(player, p.focus, true) {
		h.stopEdit(p.focus, false)
		p.focus = h.next(player, p.focus, 1)
	}
	if !p.dropdown.slot.IsZero() && (!h.usable(player, p.dropdown, true) || p.focus != p.dropdown) {
		h.fold(player)
	}
	top := h.modal(player)
	modal := !top.slot.IsZero() || !p.dropdown.slot.IsZero()
	if s, ok := h.resolve(top); ok && s.state[top.index].closing {
		h.cancelGesture(player)
		claims.BlockGameplay()
		return
	}
	composing := false
	if h.pointerFor(player, keyboard, in) {
		h.pointer(player, in, claims, dt)
	}
	if keyboard {
		composing = h.typeText(player, in, claims, before != p.focus)
	}
	enabled := !p.focus.slot.IsZero() || modal
	cancelled := false
	for cmd := nav.Navigation(0); cmd < nav.NavigationCount; cmd++ {
		hold := &p.nav[cmd]
		if !enabled && cmd != nav.Menu && !hold.active && !hold.claimed {
			continue
		}
		sig := claims.Read(cmd)
		active := sig.Strength >= .56 || hold.active && sig.Strength > .32
		trigger := sig.Pressed || active && !hold.active && cmd >= nav.Left && cmd <= nav.Down
		if !hold.active {
			hold.repeat = .38
		} else if active && !trigger {
			if h.repeatable(p.focus, cmd) {
				hold.repeat -= dt
				if hold.repeat <= 0 {
					trigger = true
					hold.repeat = .09
				}
			}
		}
		if composing && (active || trigger) {
			hold.claimed = true
		}
		// Escape can back both Cancel and the project's Pause action.
		if cmd == nav.Menu && cancelled && trigger {
			hold.claimed = true
			trigger = false
		}
		if !composing && trigger && (enabled || cmd == nav.Menu) && h.navigate(player, cmd, in) {
			if cmd == nav.Cancel {
				cancelled = true
			}
			if h.trace != nil {
				h.record(Receipt{Kind: "navigation", Player: player, Sender: before.key, Receiver: p.focus.key, Consumed: true})
			}
			p.fromKeys = true
			p.hover = target{}
			hold.claimed = true
		}
		if hold.claimed || modal && active {
			claims.Take(cmd)
			hold.claimed = active
		}
		hold.active = active
	}
	if modal || !h.modal(player).slot.IsZero() || !p.dropdown.slot.IsZero() {
		claims.BlockGameplay()
	}
	if p.focus != before {
		h.notify(before, player, Blur)
		h.notify(p.focus, player, Focus)
	}
	tip := p.hover
	if tip.slot.IsZero() {
		tip = p.focus
	}
	if !p.drag.source.slot.IsZero() || !p.dropdown.slot.IsZero() || !h.usable(player, tip, true) {
		tip = target{}
	}
	if tip != p.tip {
		p.tipTime = 0
		p.tip = tip
	} else {
		p.tipTime += dt
	}
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		if s.scale <= 0 || s.root.Player >= 0 && int(s.root.Player) != player || s.root.Player < 0 && player != 0 {
			continue
		}
		for _, i := range s.hints {
			w := &s.state[i]
			glyph := claims.Glyph(s.template.Items[i].Element.Action)
			if glyph != w.hint {
				w.hint = glyph
				s.layoutDirty = true
			}
		}
	}
}

func (h *Host) repeatable(t target, cmd nav.Navigation) bool {
	if cmd >= nav.Left && cmd <= nav.PageDown || cmd == nav.Increase || cmd == nav.Decrease {
		return true
	}
	s, ok := h.resolve(t)
	return ok && cmd == nav.Submit && s.template.Items[t.index].Element.Control.Repeat
}

func (h *Host) fold(player int) {
	p := &h.inputs[player]
	if s, ok := h.resolve(p.dropdown); ok {
		w := &s.state[p.dropdown.index]
		w.open = false
		w.cursor = w.chosen
	}
	p.dropdown = target{}
}

func (h *Host) ToggleMenu(player int) bool {
	if uint(player) >= uint(len(h.inputs)) {
		return false
	}
	t := h.inputs[player].focus
	if h.session != nil && player != h.session.SessionOwner() {
		if m := h.modal(player); !m.slot.IsZero() {
			if modal, ok := h.resolve(m); ok && modal.root.Player < 0 {
				return true
			}
		}
	}
	if !h.modal(player).slot.IsZero() {
		return h.dismiss(player)
	}
	for n := len(h.order) - 1; n >= 0; n-- {
		key := h.order[n]
		other, _ := h.arena.Get(key)
		if other.scale <= 0 || !h.acceptOwner(player, other) || (h.session != nil && other.root.Player < 0 && player != h.session.SessionOwner()) {
			continue
		}
		for j := range other.state {
			e := &other.template.Items[j].Element
			if e.Control.Menu && e.Kind == "dialog" && other.template.Items[j].Parent == 0 {
				from := other.at(key, 0)
				if t.slot == key {
					from = t
				}
				return h.show(from, player, e.ID)
			}
			if e.Control.Menu && other.eligible(j, true) {
				return h.show(other.at(key, j), player, e.Control.Target)
			}
		}
	}
	return false
}

func (h *Host) navigate(player int, cmd nav.Navigation, in *raw.State) bool {
	if cmd == nav.Menu {
		return h.ToggleMenu(player)
	}
	p := &h.inputs[player]
	t := p.focus
	s, ok := h.resolve(t)
	if cmd == nav.Cancel {
		if h.session != nil && player != h.session.SessionOwner() {
			if modal, ok := h.resolve(h.modal(player)); ok && modal.root.Player < 0 {
				return true
			}
		}
		if ok && !h.notify(t, player, Cancel) {
			return true
		}
		switch {
		case p.pointerOwned || !p.drag.source.slot.IsZero():
			h.cancelGesture(player)
		case !p.dropdown.slot.IsZero():
			h.fold(player)
		case ok && s.state[t.index].editing:
			h.stopEdit(t, false)
		default:
			return h.dismiss(player)
		}
		return true
	}
	if !ok || !h.usable(player, t, true) {
		return false
	}
	i := t.index
	e := &s.template.Items[i].Element
	w := &s.state[i]
	if w.editing {
		if cmd == nav.Submit && (e.Control.Multiline && in.KeyMods(raw.KeyEnter)&raw.ModCtrl == 0) {
			h.insertText(t, "\n")
			return true
		}
		if cmd == nav.Submit || cmd == nav.Next || cmd == nav.Previous {
			if !h.stopEdit(t, true) {
				return true
			}
			h.activate(t, player)
			if cmd == nav.Submit {
				return true
			}
		} else {
			return true
		}
	}
	if cmd == nav.Submit {
		h.submit(player, t, nil)
		return true
	}
	if cmd == nav.Next || cmd == nav.Previous {
		h.fold(player)
		d := 1
		if cmd == nav.Previous {
			d = -1
		}
		p.focus = h.next(player, t, d)
		return true
	}
	if cmd == nav.PriorTab || cmd == nav.NextTab {
		for j := range s.boxes {
			if s.template.Items[j].Element.Kind == "tabs" && s.eligible(j, true) {
				d := 1
				if cmd == nav.PriorTab {
					d = -1
				}
				h.cycleTabs(s.at(t.slot, j), player, d)
				return true
			}
		}
		return false
	}
	prev := cmd == nav.Left || cmd == nav.Up || cmd == nav.Decrease || cmd == nav.PageUp || cmd == nav.Home
	d := 1
	if prev {
		d = -1
	}
	if e.Kind == "slider" || e.Kind == "stepper" {
		if cmd == nav.Home || cmd == nav.End || cmd == nav.Decrease || cmd == nav.Increase || cmd >= nav.Left && cmd <= nav.Down && (cmd >= nav.Up) == e.Control.Vertical {
			if e.Control.Reverse {
				d = -d
			}
			v := w.value + float32(d)*s.numeric(i).Step
			if cmd == nav.Home {
				v = s.numeric(i).Min
			}
			if cmd == nav.End {
				v = s.numeric(i).Max
			}
			h.adjust(t, player, v, true)
			return true
		}
	}
	if e.Kind == "tabs" && (cmd == nav.Left || cmd == nav.Right) {
		h.cycleTabs(t, player, d)
		return true
	}
	if (e.Kind == "list" || e.Kind == "dropdown" && w.open) && cmd >= nav.Up && cmd <= nav.PageDown {
		j := w.cursor + d
		switch cmd {
		case nav.PageUp, nav.PageDown:
			j = min(len(w.options)-1, max(0, w.cursor+d*s.window(i)))
		case nav.Home:
			j, d = 0, 1
		case nav.End:
			j, d = len(w.options)-1, -1
		}
		for ; j >= 0 && j < len(w.options); j += d {
			if w.options[j].Disabled {
				continue
			}
			w.cursor = j
			s.revealChoice(i)
			if e.Kind == "list" {
				h.selectOption(t, player, j)
			}
			return true
		}
		if w.open || cmd != nav.Up && cmd != nav.Down {
			return true
		}
	}
	if !p.dropdown.slot.IsZero() {
		return true
	}
	if cmd >= nav.Left && cmd <= nav.Down {
		p.focus = h.direction(t, cmd)
		return true
	}
	return false
}

func (h *Host) cycleTabs(t target, player, d int) {
	s, ok := h.resolve(t)
	if !ok {
		return
	}
	w := &s.state[t.index]
	n := len(w.options)
	for step := 1; step <= n; step++ {
		j := (w.chosen + n + d*step) % n
		if w.options[j].Disabled {
			continue
		}
		p := &h.inputs[player]
		if old := s.locate(t.index, w.selected().Panel); old >= 0 && p.focus.slot == t.slot && s.descendant(p.focus.index, old) {
			s.state[old].lastFocus = p.focus
		}
		h.selectOption(t, player, j)
		h.layout(h.surface.Width, h.surface.Height)
		p.focus = t
		if next := s.locate(t.index, w.selected().Panel); next >= 0 {
			if prev := s.state[next].lastFocus; h.usable(player, prev, true) {
				p.focus = prev
			}
		}
		return
	}
}

// SuspendInput releases transient ownership while a system dialog is above the screen.
func (h *Host) SuspendInput() {
	for i := range h.inputs {
		h.cancelGesture(i)
		h.fold(i)
		p := &h.inputs[i]
		h.stopEdit(p.focus, false)
		*p = playerState{focus: p.focus}
	}
}
