package input

import (
	"aego/contracts/inputactions"
	"aego/core/mathx"
	raw "aego/platform/input"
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

var defaultsUI = [inputactions.NavigationCount]struct {
	key raw.Scancode
	pad raw.PadButton
}{
	inputactions.Cancel: {raw.KeyEscape, raw.PadB}, inputactions.Menu: {0, raw.PadStart},
	inputactions.Previous: {raw.KeyTab, raw.PadButtonCount}, inputactions.Next: {raw.KeyTab, raw.PadButtonCount},
	inputactions.Left: {raw.KeyLeft, raw.PadLeft}, inputactions.Right: {raw.KeyRight, raw.PadRight},
	inputactions.Up: {raw.KeyUp, raw.PadUp}, inputactions.Down: {raw.KeyDown, raw.PadDown},
	inputactions.Home: {raw.KeyHome, raw.PadButtonCount}, inputactions.End: {raw.KeyEnd, raw.PadButtonCount},
	inputactions.PageUp: {raw.KeyPageUp, raw.PadButtonCount}, inputactions.PageDown: {raw.KeyPageDown, raw.PadButtonCount},
	inputactions.PriorTab: {0, raw.PadLB}, inputactions.NextTab: {0, raw.PadRB},
	inputactions.Decrease: {0, raw.PadButtonCount}, inputactions.Increase: {0, raw.PadButtonCount},
	inputactions.Submit: {raw.KeyEnter, raw.PadA}, inputactions.Join: {0, raw.PadStart},
}

func (n *navigationFrame) Read(cmd inputactions.Navigation) inputactions.Signal {
	var sig inputactions.Signal
	if cmd >= inputactions.NavigationCount {
		return sig
	}
	if i, ok := n.s.acts[cmd.Name()]; ok {
		a := &n.s.cfg.Actions[i]
		for j := range a.Bindings {
			v, _, p, _ := n.s.binding(&a.Bindings[j], a, &n.r)
			sig.Strength = max(sig.Strength, mathx.Abs(v.X))
			sig.Pressed = sig.Pressed || p
		}
		return sig
	}
	d := defaultsUI[cmd]
	if n.r.kbm && d.key != 0 && (d.key != raw.KeyTab || (n.r.in.Mods()&raw.ModShift != 0) == (cmd == inputactions.Previous)) {
		if n.r.in.KeyDown(d.key) {
			sig.Strength = 1
		}
		sig.Pressed = n.r.in.KeyPressed(d.key)
	}
	if d.pad < raw.PadButtonCount {
		b := n.r.read(Control{Device: DevPadButton, Code: uint16(d.pad)})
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
	if i, ok := n.s.acts[cmd.Name()]; ok {
		n.mask.take(&n.s.cfg.Actions[i], n.r.pads, -1)
		return
	}
	d := defaultsUI[cmd]
	if n.r.kbm && d.key != 0 {
		n.Key(d.key)
	}
	if d.pad < raw.PadButtonCount {
		n.set(Control{Device: DevPadButton, Code: uint16(d.pad)}, n.r.pads, -1)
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
		action := &s.cfg.Actions[index]
		for p := 0; p < s.players && !toggle; p++ {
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
	return open || toggle || m.Opened()
}
