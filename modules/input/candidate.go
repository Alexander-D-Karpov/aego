package input

import (
	"errors"
	"math"
	"slices"
	"strconv"

	nav "go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/schema"
	raw "go.akarpov.ru/aego/platform/input"
)

func seatID(p int, name string) string {
	if p == 0 {
		return BindPrefix + name
	}
	return ID + ".seat" + strconv.Itoa(p) + ".bind." + name
}
func validateBindings(k Kind) func(schema.Value) error {
	return func(v schema.Value) error {
		if len(v.List) > 64 {
			return bad("too many bindings")
		}
		for _, item := range v.List {
			if len(item.S) > 512 {
				return bad("binding too long")
			}
			b, err := ParseBinding(item.S)
			if err != nil {
				return err
			}
			if !b.fits(k) || math.IsNaN(float64(b.Scale)) || math.IsInf(float64(b.Scale), 0) || !(b.Deadzone >= 0 && b.Deadzone < 1) {
				return bad("invalid binding for " + k.String())
			}
		}
		return nil
	}
}
func (s *Service) Controls(p int) []nav.ControlInfo {
	if p < 0 || p >= s.players {
		return nil
	}
	var out []nav.ControlInfo
	for i := range s.cfg.Actions {
		a := s.action(p, i)
		if a.Kind >= Pointer {
			continue
		}
		x := nav.ControlInfo{Setting: seatID(p, a.Name), Action: a.Name, Kind: a.Kind.String()}
		for ci, row := range s.ctxActs {
			if slices.Contains(row, i) {
				x.Contexts = append(x.Contexts, s.cfg.Contexts[ci].Name)
			}
		}
		for j := range a.Bindings {
			x.Glyphs = append(x.Glyphs, a.Bindings[j].Glyph())
			x.Slots = append(x.Slots, a.Bindings[j].String())
		}
		out = append(out, x)
	}
	return out
}

type capture struct {
	s             *Service
	player        int
	devices       uint8
	connected     uint8
	instance      [raw.MaxPads]uint64
	mode          string
	kind          Kind
	binding       Binding
	part, total   int
	neutral, done bool
	elapsed       float32
}

func (s *Service) BeginCapture(p int, action, mode string, in *raw.State) (nav.CaptureSession, error) {
	_, a := s.slot(p, action)
	if a == nil || in == nil || s.devs[p] == 0 || a.Kind >= Pointer {
		return nil, bad("unavailable action or device")
	}
	c := &capture{s: s, player: p, kind: a.Kind, mode: mode, devices: s.devs[p], total: 1}
	switch mode {
	case "chord":
		if a.Kind == Axis2D {
			return nil, bad("choose stick or directions")
		}
		c.total = 2
	case "directions":
		if a.Kind == Button {
			return nil, bad("choose a button")
		}
		c.binding.Shape = Pair
		if a.Kind == Axis2D {
			c.binding.Shape = Quad
		}
		c.total = c.binding.count()
	case "single":
	default:
		return nil, bad("unknown capture mode")
	}
	for i := 0; i < raw.MaxPads; i++ {
		if c.devices&(2<<i) != 0 && in.PadConnected(i) {
			c.connected |= 1 << i
			c.instance[i] = in.PadGeneration(i)
		}
	}
	if c.devices&1 == 0 && c.connected == 0 {
		return nil, bad("controller disconnected")
	}
	return c, nil
}
func (c *capture) Step() (int, int) { return c.part + 1, c.total }
func (c *capture) Cancel()          { c.done = true }
func (c *capture) read(in *raw.State) (Control, bool) {
	if c.devices&1 != 0 {
		for i := raw.Scancode(1); i < raw.ScancodeCount; i++ {
			if in.KeyDown(i) || c.neutral && in.KeyPressed(i) {
				if _, ok := raw.KeyName(i); ok {
					return Control{DevKey, uint16(i)}, true
				}
			}
		}
		for i := raw.Button(0); i < raw.ButtonCount; i++ {
			if in.ButtonDown(i) || c.neutral && in.ButtonPressed(i) {
				return Control{DevMouse, uint16(i)}, true
			}
		}
	}
	for i := 0; i < raw.MaxPads; i++ {
		if c.connected&(1<<i) == 0 {
			continue
		}
		for j := raw.PadButton(0); j < raw.PadButtonCount; j++ {
			if in.PadDown(i, j) || c.neutral && in.PadPressed(i, j) {
				return Control{DevPadButton, uint16(j)}, true
			}
		}
		for a := raw.PadAxis(0); a < raw.PadAxisCount; a++ {
			v := mathx.Abs(in.PadAxisValue(i, a))
			if v >= .65 {
				return Control{DevPadAxis, uint16(a)}, true
			}
			if v > .25 && !c.neutral {
				return Control{}, true
			}
		}
	}
	return Control{}, false
}

func (c *capture) Poll(in *raw.State, seconds float32) (string, error) {
	if c.done || in == nil {
		return "", errors.New("capture is closed")
	}
	c.elapsed += seconds
	if !(c.elapsed < 15) || c.devices != c.s.devs[c.player] || c.devices&1 != 0 && in.KeyPressed(raw.KeyEscape) {
		c.Cancel()
		return "", bad("binding cancelled")
	}
	for i := 0; i < raw.MaxPads; i++ {
		if c.connected&(1<<i) != 0 && c.neutral && in.PadPressed(i, raw.PadBack) {
			c.Cancel()
			return "", bad("binding cancelled")
		}
		if c.connected&(1<<i) != 0 && (!in.PadConnected(i) || in.PadGeneration(i) != c.instance[i]) {
			c.Cancel()
			return "", bad("controller disconnected")
		}
	}
	x, held := c.read(in)
	if !held {
		c.neutral = true
		return "", nil
	}
	if !c.neutral {
		return "", nil
	}
	c.neutral = false
	b := &c.binding
	if c.kind == Axis2D && b.Shape == Single {
		if x.Device != DevPadAxis || x.Code > uint16(raw.PadRightY) {
			return "", nil
		}
		x = Control{DevStick, x.Code / 2}
	}
	if b.Uses(x) || x.Analog() && c.total > 1 {
		return "", nil
	}
	if c.mode == "chord" && c.part == 0 {
		b.Mod = x
	} else {
		i := c.part
		if c.mode == "chord" {
			i = 0
		}
		b.Parts[i] = x
	}
	c.part++
	if c.part < c.total {
		return "", nil
	}
	c.done = true
	b.finish()
	if !b.fits(c.kind) {
		return "", bad("incompatible control")
	}
	return b.String(), nil
}

func (s *Service) coactive(p, i, j int) bool {
	left, right := false, false
	for ci, row := range s.ctxActs {
		l, r := slices.Contains(row, i), slices.Contains(row, j)
		if l && r {
			return true
		}
		if slices.Contains(s.contextOrder(p), ci) {
			left = left || l
			right = right || r
		}
	}
	return left && right
}
func overlap(a, b Binding) bool {
	check := func(c Control) bool {
		if c.IsZero() {
			return false
		}
		if b.Uses(c) {
			return true
		}
		if c.Device == DevStick {
			return b.Uses(Control{DevPadAxis, c.Code * 2}) || b.Uses(Control{DevPadAxis, c.Code*2 + 1})
		}
		return c.Device == DevPadAxis && c.Code <= 3 && b.Uses(Control{DevStick, c.Code / 2})
	}
	if check(a.Mod) {
		return true
	}
	for i := 0; i < a.count(); i++ {
		if check(a.Parts[i]) {
			return true
		}
	}
	return false
}

func protectedBinding(name string, slots []string) bool {
	if name != nav.Cancel.Name() && name != "Back" && name != "ToggleSettings" {
		return true
	}
	for _, slot := range slots {
		b, err := ParseBinding(slot)
		if err == nil && b.Mod.IsZero() && !b.analog() && b.Shape == Single {
			return true
		}
	}
	return false
}

// Plan checks parts and simultaneous contexts against the complete draft, including earlier edits.
func (s *Service) Plan(p int, action string, slot int, candidate string, current func(string) []string) (nav.Proposal, error) {
	var out nav.Proposal
	_, a := s.slot(p, action)
	b, err := ParseBinding(candidate)
	if err != nil || a == nil || !b.fits(a.Kind) || current == nil {
		return out, bad("incompatible action or binding")
	}
	id := seatID(p, action)
	original := current(id)
	if slot < 0 || slot > len(original) || slot >= 64 {
		return out, bad("invalid slot")
	}
	next := slices.Clone(original)
	var old Binding
	if slot == len(next) {
		next = append(next, b.String())
	} else {
		old, _ = ParseBinding(next[slot])
		next[slot] = b.String()
	}
	if !protectedBinding(action, next) {
		return out, bad("keep a direct Back binding")
	}
	edit := nav.Replacement{Setting: id, Slots: next}
	out.Replace = []nav.Replacement{edit}
	ai := s.acts[action]
	swapIndex := -1
	for j := range s.cfg.Actions {
		if ai != j && !s.coactive(p, ai, j) {
			continue
		}
		other := s.action(p, j)
		key := seatID(p, other.Name)
		prev := current(key)
		var kept []string
		for k, v := range prev {
			if ai == j && slot == k {
				kept = append(kept, v)
				continue
			}
			x, e := ParseBinding(v)
			if e != nil {
				return out, e
			}
			if !overlap(b, x) {
				kept = append(kept, v)
				continue
			}
			if ai == j {
				return out, bad("another slot uses this control")
			}
			out.Conflicts = append(out.Conflicts, other.Name)
			if len(out.Conflicts) == 1 && old.text != "" && a.Kind == other.Kind && old.fits(other.Kind) {
				swap := slices.Clone(prev)
				swap[k] = old.String()
				if protectedBinding(other.Name, swap) {
					out.Swap = []nav.Replacement{edit, {Setting: key, Slots: swap}}
					swapIndex = j
				}
			}
		}
		if len(kept) < len(prev) {
			if !protectedBinding(other.Name, kept) {
				out.Replace = nil
			} else if out.Replace != nil {
				out.Replace = append(out.Replace, nav.Replacement{Setting: key, Slots: kept})
			}
		}
	}
	if len(out.Conflicts) != 1 {
		out.Swap = nil
	}
	if len(out.Swap) > 0 {
		for j, a := range s.cfg.Actions {
			if !s.coactive(p, swapIndex, j) {
				continue
			}
			slots := current(seatID(p, a.Name))
			if j == ai {
				slots = next
			}
			for _, v := range slots {
				x, _ := ParseBinding(v)
				if j == swapIndex && overlap(x, b) {
					continue
				}
				if overlap(x, old) {
					out.Swap = nil
				}
			}
		}
	}
	if out.Replace == nil && len(out.Swap) == 0 {
		return out, bad("keep a direct Back binding")
	}
	return out, nil
}
