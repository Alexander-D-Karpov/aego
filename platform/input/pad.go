package input

const MaxPads = 4

type PadButton uint8

const (
	PadA PadButton = iota
	PadB
	PadX
	PadY
	PadBack
	PadGuide
	PadStart
	PadL3
	PadR3
	PadLB
	PadRB
	PadUp
	PadDown
	PadLeft
	PadRight
	PadButtonCount
)

type PadAxis uint8

const (
	PadLeftX PadAxis = iota
	PadLeftY
	PadRightX
	PadRightY
	PadLT
	PadRT
	PadAxisCount
)

var padButtonNames = [PadButtonCount]string{"A", "B", "X", "Y", "Back", "Guide", "Start", "L3", "R3", "LB", "RB", "DPadUp", "DPadDown", "DPadLeft", "DPadRight"}

var padAxisNames = [PadAxisCount]string{"LeftX", "LeftY", "RightX", "RightY", "LT", "RT"}

func (b PadButton) String() string {
	if b < PadButtonCount {
		return padButtonNames[b]
	}
	return ""
}

func (a PadAxis) String() string {
	if a < PadAxisCount {
		return padAxisNames[a]
	}
	return ""
}

type PadEvent struct {
	ID     uint32
	Button PadButton
	Axis   PadAxis
	Value  float32
	Name   string
}

const (
	padDown uint8 = 1 << iota
	padPressed
	padReleased
)

type pad struct {
	on         bool
	id         uint32
	name       string
	generation uint64
	order      [PadButtonCount]uint16
	buttons    [PadButtonCount]uint8
	axes       [PadAxisCount]float32
}

// MapPad overlays a keyboard adapter on a private frame, leaving occupied hardware slots intact.
func (s *State) MapPad(index int, epoch uint64, buttons [PadButtonCount]Scancode) bool {
	if index < 0 || index >= MaxPads || s.PadConnected(index) || epoch == 0 {
		return false
	}
	p := &s.pads[index]
	*p = pad{on: true, name: "Keyboard gamepad", generation: epoch | 1<<63}
	for i, k := range buttons {
		if k == 0 {
			continue
		}
		if s.KeyDown(k) {
			p.buttons[i] |= padDown
		}
		if s.KeyPressed(k) {
			p.buttons[i] |= padPressed
			p.order[i] = s.KeyPressOrder(k)
		}
		if s.KeyReleased(k) {
			p.buttons[i] |= padReleased
		}
	}
	return true
}

func (s *State) padSlot(id uint32) int {
	for i := range s.pads {
		if s.pads[i].on && s.pads[i].id == id {
			return i
		}
	}
	return -1
}

func (s *State) ApplyPadAdded(id uint32, name string) int {
	if i := s.padSlot(id); i >= 0 {
		return i
	}
	for i := range s.pads {
		if !s.pads[i].on {
			s.padSequence++
			s.pads[i] = pad{on: true, id: id, name: name, generation: s.padSequence}
			return i
		}
	}
	return -1
}

func (s *State) ApplyPadRemoved(id uint32) {
	i := s.padSlot(id)
	if i < 0 {
		return
	}
	p := &s.pads[i]
	p.on = false
	for b, v := range p.buttons {
		if v&padDown != 0 {
			p.buttons[b] = padReleased
		} else {
			p.buttons[b] = 0
		}
	}
	p.axes = [PadAxisCount]float32{}
}

func (s *State) ApplyPadButton(id uint32, b PadButton, down bool) {
	i := s.padSlot(id)
	if i < 0 || b >= PadButtonCount {
		return
	}
	v := &s.pads[i].buttons[b]
	switch {
	case down && *v&padDown == 0:
		if *v&padPressed == 0 {
			s.sequence++
			s.pads[i].order[b] = s.sequence
		}
		*v |= padDown | padPressed
	case !down && *v&padDown != 0:
		*v = (*v &^ padDown) | padReleased
	}
}

func (s *State) ApplyPadAxis(id uint32, a PadAxis, v float32) {
	if i := s.padSlot(id); i >= 0 && a < PadAxisCount {
		s.pads[i].axes[a] = v
	}
}

func (s *State) beginPads() {
	for i := range s.pads {
		for b := range s.pads[i].buttons {
			s.pads[i].buttons[b] &= padDown
		}
	}
}

func (s *State) resetPads() {
	for i := range s.pads {
		p := &s.pads[i]
		for b, v := range p.buttons {
			if v&padDown != 0 {
				p.buttons[b] = padReleased
			}
		}
		p.axes = [PadAxisCount]float32{}
	}
}

func (s *State) padButton(i int, b PadButton) uint8 {
	if i < 0 || i >= MaxPads || b >= PadButtonCount {
		return 0
	}
	return s.pads[i].buttons[b]
}

func (s *State) PadConnected(i int) bool {
	return i >= 0 && i < MaxPads && s.pads[i].on
}

// PadIdentity changes on reconnection and is never a persistent player ID.
func (s *State) PadIdentity(i int) uint32 {
	if s.PadConnected(i) {
		return s.pads[i].id
	}
	return 0
}
func (s *State) PadName(i int) string {
	if !s.PadConnected(i) {
		return ""
	}
	return s.pads[i].name
}

func (s *State) PadDown(i int, b PadButton) bool {
	return s.padButton(i, b)&padDown != 0
}

func (s *State) PadPressed(i int, b PadButton) bool {
	return s.padButton(i, b)&padPressed != 0
}

func (s *State) PadReleased(i int, b PadButton) bool {
	return s.padButton(i, b)&padReleased != 0
}

func (s *State) PadAxisValue(i int, a PadAxis) float32 {
	if i < 0 || i >= MaxPads || a >= PadAxisCount {
		return 0
	}
	return s.pads[i].axes[a]
}

func (s *State) CopyPads(src *State) {
	s.pads = src.pads
}

func (s *State) PadGeneration(i int) uint64 {
	if !s.PadConnected(i) {
		return 0
	}
	return s.pads[i].generation
}
func (s *State) PadPressOrder(i int, b PadButton) uint16 {
	if !s.PadConnected(i) || b >= PadButtonCount {
		return 0
	}
	return s.pads[i].order[b]
}
func (s *State) KeyPressOrder(k Scancode) uint16 {
	if !k.Valid() {
		return 0
	}
	return s.keyOrder[k]
}

// SuppressPadButton removes one captured control from a private routing copy.
func (s *State) SuppressPadButton(slot int, button PadButton) {
	if s.PadConnected(slot) && button < PadButtonCount {
		s.pads[slot].buttons[button] = 0
		s.pads[slot].order[button] = 0
	}
}
