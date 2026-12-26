package input

import (
	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/mathx"
	raw "go.akarpov.ru/aego/platform/input"
)

// navigationFrame shares the active project's bindings, device assignment and consume mask.
type navigationFrame struct {
	*mask
	s     *Service
	p     int
	r     reader
	block bool
}

func (n *navigationFrame) Glyph(name string) string { return n.s.GlyphP(n.p, name) }

func (n *navigationFrame) BlockGameplay() {
	n.block = true
	if n.r.kbm {
		for i := range n.keys {
			n.keys[i] = -1
		}
		for i := range n.mouse {
			n.mouse[i] = -1
		}
	}
}

// Legacy projects expose Pause. An explicit UIMenu action always takes priority.
func (n *navigationFrame) navigationAction(cmd inputactions.Navigation) (int, bool) {
	i, ok := n.s.acts[cmd.Name()]
	if !ok && cmd == inputactions.Menu {
		i, ok = n.s.acts["Pause"]
	}
	return i, ok
}

func (n *navigationFrame) Read(cmd inputactions.Navigation) inputactions.Signal {
	var sig inputactions.Signal
	if cmd >= inputactions.NavigationCount {
		return sig
	}
	if i, ok := n.navigationAction(cmd); ok {
		st := &n.s.states[n.p*len(n.s.cfg.Actions)+i]
		if st.inj {
			sig.Strength = mathx.Abs(st.injVal.X)
			sig.Pressed = sig.Strength >= PressPoint && !st.down
			return sig
		}
		a := n.s.action(n.p, i)
		for j := range a.Bindings {
			v, _, p, _ := n.s.binding(&a.Bindings[j], a, &n.r)
			sig.Strength = max(sig.Strength, mathx.Abs(v.X))
			sig.Pressed = sig.Pressed || p
		}
		return sig
	}
	d := inputactions.DefaultNavigation(cmd)
	if n.r.kbm && d.Key != 0 && (d.Key != raw.KeyTab || (n.r.in.Mods()&raw.ModShift != 0) == (cmd == inputactions.Previous)) {
		if n.r.in.KeyDown(d.Key) {
			sig.Strength = 1
		}
		sig.Pressed = n.r.in.KeyPressed(d.Key)
	}
	if d.Pad < raw.PadButtonCount {
		b := n.r.read(Control{Device: DevPadButton, Code: uint16(d.Pad)})
		sig.Strength = max(sig.Strength, b.v)
		sig.Pressed = sig.Pressed || b.pressed
	}
	if cmd >= inputactions.Left && cmd <= inputactions.Down {
		axis := raw.PadLeftX
		if cmd >= inputactions.Up {
			axis = raw.PadLeftY
		}
		v := n.r.read(Control{Device: DevPadAxis, Code: uint16(axis)}).v
		if cmd == inputactions.Left || cmd == inputactions.Up {
			v = -v
		}
		sig.Strength = max(sig.Strength, v)
	}
	return sig
}

func (n *navigationFrame) Take(cmd inputactions.Navigation) {
	if cmd >= inputactions.NavigationCount {
		return
	}
	if i, ok := n.navigationAction(cmd); ok {
		n.mask.take(n.s.action(n.p, i), n.r.pads, -1)
		return
	}
	d := inputactions.DefaultNavigation(cmd)
	if n.r.kbm && d.Key != 0 {
		n.Key(d.Key)
	}
	if d.Pad < raw.PadButtonCount {
		n.set(Control{Device: DevPadButton, Code: uint16(d.Pad)}, n.r.pads, -1)
	}
	if cmd >= inputactions.Left && cmd <= inputactions.Down {
		axis := raw.PadLeftX
		if cmd >= inputactions.Up {
			axis = raw.PadLeftY
		}
		n.set(Control{Device: DevPadAxis, Code: uint16(axis)}, n.r.pads, -1)
	}
}

// routeSystem consumes both opening and closing edges before any player buffers them.
func (s *Service) routeSystem(in *raw.State) bool {
	m := s.menu
	if m == nil {
		return false
	}
	open := m.Opened()
	if in == nil || s.clock.Barrier || s.rebind.on {
		return open
	}
	toggle := false
	if index, ok := s.acts[m.Shortcut()]; ok {
		for p := 0; p < s.players && !toggle; p++ {
			if s.lobby != nil && (p != s.SessionOwner() || !s.acceptSeat(p)) {
				continue
			}
			action := s.action(p, index)
			st := &s.states[p*len(s.cfg.Actions)+index]
			if st.inj && st.injVal.Len() >= PressPoint && !st.down {
				toggle = true
				break
			}
			r := reader{in: in, kbm: s.devs[p]&1 != 0, pads: s.devs[p] >> 1}
			for j := range action.Bindings {
				_, _, pressed, _ := s.binding(&action.Bindings[j], action, &r)
				if pressed {
					toggle = true
					break
				}
			}
		}
	}
	if open || toggle {
		m.HandleInput(in, toggle)
	}
	if !toggle && open && m.Opened() {
		if v, ok := m.(inputactions.MenuRouting); ok && v.InDocument() {
			return false
		}
	}
	return open || toggle || m.Opened()
}
