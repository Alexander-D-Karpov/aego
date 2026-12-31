package input

import (
	"unicode/utf8"

	"go.akarpov.ru/aego/core/mathx"
)

type Button uint8

const (
	MouseLeft Button = iota
	MouseRight
	MouseMiddle
	MouseX1
	MouseX2
)

const (
	ButtonCount  = 8
	TextCapacity = 64
)

var buttonNames = [...]string{"left", "right", "middle", "x1", "x2"}

func (b Button) String() string {
	if int(b) < len(buttonNames) {
		return buttonNames[b]
	}
	return "other"
}

const (
	flagDown uint8 = 1 << iota
	flagPressed
	flagReleased
	flagRepeat
)

type KeyEvent struct {
	Scan   Scancode
	Key    Keycode
	Mods   Mods
	Repeat bool
}

type MouseEvent struct {
	PointerID        int32
	Touch, Cancelled bool
	Pos              mathx.Vec2
	Delta            mathx.Vec2
	Wheel            mathx.Vec2
	Button           Button
	Precise          bool
	Flipped          bool
}

type Composition struct {
	Updated       bool
	Text          string
	Start, Length int
}

type Frame struct {
	Keys                    [ScancodeCount]uint8
	Buttons                 [ButtonCount]uint8
	MousePos                mathx.Vec2
	PressPos, ReleasePos    mathx.Vec2
	PointerID               int32
	Touch, PointerCancelled bool
	MouseDelta              mathx.Vec2
	Wheel                   mathx.Vec2
	WheelPrecise            mathx.Vec2
	WheelFlipped            bool
	Mods                    Mods
	Text                    [TextCapacity]byte
	TextN                   uint8
	TextOverflow            string
	Preedit                 Composition
	// Boundaries holds three little-endian bytes per inter-commit offset.
	Boundaries string
}

type State struct {
	f           Frame
	pads        [MaxPads]pad
	padSequence uint64
	sequence    uint16
	keyOrder    [ScancodeCount]uint16
}

func (s *State) clearWheel() {
	s.f.Wheel = mathx.Vec2{}
	s.f.WheelPrecise = mathx.Vec2{}
	s.f.WheelFlipped = false
}

func (s *State) BeginFrame() {
	s.sequence = 0
	clear(s.keyOrder[:])
	for i := range s.pads {
		clear(s.pads[i].order[:])
	}
	for i, v := range s.f.Keys {
		s.f.Keys[i] = v & flagDown
	}
	for i, v := range s.f.Buttons {
		s.f.Buttons[i] = v & flagDown
	}
	s.f.MouseDelta = mathx.Vec2{}
	s.clearWheel()
	s.clearText()
	s.f.PointerCancelled = false
	s.beginPads()
}

func (s *State) Reset() {
	s.f.PointerCancelled = true
	s.clearText()
	for i, v := range s.f.Keys {
		if v&flagDown != 0 {
			s.f.Keys[i] = (v &^ (flagDown | flagRepeat)) | flagReleased
		}
	}
	for i, v := range s.f.Buttons {
		if v&flagDown != 0 {
			s.f.Buttons[i] = (v &^ flagDown) | flagReleased
		}
	}
	s.f.MouseDelta = mathx.Vec2{}
	s.clearWheel()
	s.f.Mods = 0
	s.resetPads()
}

func (s *State) ApplyKeyDown(scan Scancode, key Keycode, mods Mods, repeat bool) {
	s.f.Mods = mods
	if !scan.Valid() {
		return
	}
	s.f.Keys[scan] = s.f.Keys[scan]&15 | uint8(mods)<<4
	if repeat {
		s.f.Keys[scan] |= flagRepeat
		return
	}
	if s.f.Keys[scan]&(flagDown|flagPressed) == 0 {
		s.sequence++
		s.keyOrder[scan] = s.sequence
	}
	apply(&s.f.Keys[scan], true)
}

// SuppressKey consumes a captured key on a private copy of the input state.
func (s *State) SuppressKey(k Scancode) {
	if !k.Valid() {
		return
	}
	if s.KeyRepeated(k) {
		s.clearText()
	}
	s.f.Keys[k], s.keyOrder[k] = 0, 0
	switch k {
	case KeyLShift, KeyRShift:
		if !s.KeyDown(KeyLShift) && !s.KeyDown(KeyRShift) {
			s.f.Mods &^= ModShift
		}
	case KeyLAlt, KeyRAlt:
		if !s.KeyDown(KeyLAlt) && !s.KeyDown(KeyRAlt) {
			s.f.Mods &^= ModAlt
		}
	case KeyLCtrl, KeyRCtrl:
		if !s.KeyDown(KeyLCtrl) && !s.KeyDown(KeyRCtrl) {
			s.f.Mods &^= ModCtrl
		}
	case KeyLGUI, KeyRGUI:
		if !s.KeyDown(KeyLGUI) && !s.KeyDown(KeyRGUI) {
			s.f.Mods &^= ModSuper
		}
	}
}

// KeyMods preserves Shift, Ctrl, Alt and Super at press time, even across a same-frame keyup.
func (s *State) KeyMods(k Scancode) Mods {
	if s.KeyRepeated(k) {
		return Mods(s.f.Keys[k] >> 4)
	}
	return s.f.Mods
}

func (s *State) KeyRepeated(k Scancode) bool {
	return int(k) < ScancodeCount && s.f.Keys[k]&(flagPressed|flagRepeat) != 0
}

func (s *State) ApplyKeyUp(scan Scancode, key Keycode, mods Mods) {
	s.f.Mods = mods
	if !scan.Valid() {
		return
	}
	apply(&s.f.Keys[scan], false)
}

func (s *State) ApplyMouseMove(pos, delta mathx.Vec2) {
	s.f.MousePos = pos
	s.f.MouseDelta = s.f.MouseDelta.Add(delta)
}

func (s *State) Pointer() (id int32, touch, cancelled bool) {
	return s.f.PointerID, s.f.Touch, s.f.PointerCancelled
}
func (s *State) ReleasePos() mathx.Vec2 { return s.f.ReleasePos }
func (s *State) PressPos() mathx.Vec2   { return s.f.PressPos }
func (s *State) ApplyMouseDown(pos mathx.Vec2, b Button) {
	s.ApplyPointer(MouseEvent{Pos: pos, Button: b}, true)
}

func (s *State) ApplyPointer(e MouseEvent, down bool) {
	pos, b := e.Pos, e.Button
	if b == MouseLeft {
		if s.ButtonDown(b) && s.f.PointerID != e.PointerID {
			return
		}
		if down && !s.ButtonDown(b) {
			s.f.PressPos, s.f.PointerID, s.f.Touch = pos, e.PointerID, e.Touch
		}
		if !down && s.ButtonDown(b) {
			s.f.ReleasePos = pos
		}
		if e.Cancelled {
			s.f.PointerCancelled = true
		}
	}
	s.f.MousePos = pos
	if int(b) >= ButtonCount {
		return
	}
	apply(&s.f.Buttons[b], down)
}

func (s *State) ApplyMouseUp(pos mathx.Vec2, b Button) {
	s.ApplyPointer(MouseEvent{Pos: pos, Button: b}, false)
}

func (s *State) ApplyWheel(pos, wheel mathx.Vec2) {
	s.ApplyScroll(pos, wheel, false, false)
}

func (s *State) ApplyScroll(pos, wheel mathx.Vec2, precise, flipped bool) {
	s.f.MousePos = pos
	s.f.Wheel = s.f.Wheel.Add(wheel)
	if precise {
		s.f.WheelPrecise = s.f.WheelPrecise.Add(wheel)
	}
	if flipped {
		s.f.WheelFlipped = true
	}
}

func (s *State) WheelLines() mathx.Vec2 {
	return s.f.Wheel.Sub(s.f.WheelPrecise)
}

func (s *State) WheelPrecise() mathx.Vec2 {
	return s.f.WheelPrecise
}

func (s *State) WheelFlipped() bool {
	return s.f.WheelFlipped
}

func (s *State) clearText() {
	s.f.TextN, s.f.TextOverflow, s.f.Preedit, s.f.Boundaries = 0, "", Composition{}, ""
}

func (s *State) ApplyEditing(text string, start, length int) {
	if len(text) <= 256<<10 && utf8.ValidString(text) {
		s.f.Preedit = Composition{true, text, start, length}
	}
}
func (s *State) Editing() Composition { return s.f.Preedit }

func (s *State) ApplyText(text []byte) {
	f := &s.f
	n := int(f.TextN) + len(f.TextOverflow)
	if len(text) == 0 || len(text) > (256<<10)-n || len(f.Boundaries) >= 3*255 || !utf8.Valid(text) {
		return
	}
	if n > 0 {
		f.Boundaries += string([]byte{byte(n), byte(n >> 8), byte(n >> 16)})
	}
	if n+len(text) <= TextCapacity {
		f.TextN += uint8(copy(f.Text[n:], text))
	} else if f.TextOverflow != "" {
		f.TextOverflow += string(text)
	} else {
		f.TextOverflow = string(f.Text[:n]) + string(text)
		f.TextN = 0
	}
	if f.Preedit.Updated {
		f.Preedit = Composition{Updated: true}
	}
}

// ForEachCommit preserves operation boundaries even when several commits shared a frame.
func (s *State) ForEachCommit(fn func(string)) {
	if s.f.TextN == 0 && s.f.TextOverflow == "" {
		return
	}
	str := s.f.TextOverflow
	if str == "" {
		str = string(s.f.Text[:s.f.TextN])
	}
	prev := 0
	for b := s.f.Boundaries; len(b) >= 3; b = b[3:] {
		n := int(b[0]) | int(b[1])<<8 | int(b[2])<<16
		if n <= prev || n >= len(str) {
			return
		}
		fn(str[prev:n])
		prev = n
	}
	fn(str[prev:])
}

func apply(flags *uint8, down bool) {
	if down {
		if *flags&flagDown == 0 {
			*flags |= flagDown | flagPressed
		}
		return
	}
	if *flags&flagDown != 0 {
		*flags = (*flags &^ flagDown) | flagReleased
	}
}

func (s *State) KeyDown(k Scancode) bool {
	return int(k) < ScancodeCount && s.f.Keys[k]&flagDown != 0
}

func (s *State) KeyPressed(k Scancode) bool {
	return int(k) < ScancodeCount && s.f.Keys[k]&flagPressed != 0
}

func (s *State) KeyReleased(k Scancode) bool {
	return int(k) < ScancodeCount && s.f.Keys[k]&flagReleased != 0
}

func (s *State) Mods() Mods {
	return s.f.Mods
}

func (s *State) MousePos() mathx.Vec2 {
	return s.f.MousePos
}

func (s *State) MouseDelta() mathx.Vec2 {
	return s.f.MouseDelta
}

func (s *State) Wheel() mathx.Vec2 {
	return s.f.Wheel
}

func (s *State) ButtonDown(b Button) bool {
	return int(b) < ButtonCount && s.f.Buttons[b]&flagDown != 0
}

func (s *State) ButtonPressed(b Button) bool {
	return int(b) < ButtonCount && s.f.Buttons[b]&flagPressed != 0
}

func (s *State) ButtonReleased(b Button) bool {
	return int(b) < ButtonCount && s.f.Buttons[b]&flagReleased != 0
}

func (s *State) Text() []byte {
	if s.f.TextOverflow != "" {
		return []byte(s.f.TextOverflow)
	}
	return s.f.Text[:s.f.TextN]
}

func (s *State) EachDown(fn func(Scancode)) {
	for i, v := range s.f.Keys {
		if v&flagDown != 0 {
			fn(Scancode(i))
		}
	}
}

func (s *State) DownCount() int {
	n := 0
	for _, v := range s.f.Keys {
		if v&flagDown != 0 {
			n++
		}
	}
	return n
}

func (s *State) Snapshot() Frame {
	return s.f
}

func (s *State) Restore(f Frame) {
	s.f = f
}
