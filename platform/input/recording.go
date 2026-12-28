package input

import (
	"errors"
	"math"

	"go.akarpov.ru/aego/core/mathx"
)

// RecordedInput keeps gameplay controls without typed text, OS device IDs or controller names.
type RecordedInput struct {
	Keys                                                            [ScancodeCount]uint8
	Buttons                                                         [ButtonCount]uint8
	MousePos, PressPos, ReleasePos, MouseDelta, Wheel, WheelPrecise mathx.Vec2
	Touch, PointerCancelled, WheelFlipped                           bool
	Mods                                                            Mods
	PressOrder                                                      [ScancodeCount]uint16
	Sequence                                                        uint16
	Pads                                                            [MaxPads]RecordedPad
}

type RecordedPad struct {
	Connected  bool
	Generation uint64
	Order      [PadButtonCount]uint16
	Buttons    [PadButtonCount]uint8
	Axes       [PadAxisCount]float32
}

func (s *State) Recording() (RecordedInput, error) {
	f := &s.f
	if f.TextN != 0 || f.TextOverflow != "" || f.Boundaries != "" || f.Preedit != (Composition{}) {
		return RecordedInput{}, errors.New("text input cannot be saved in a Play recording")
	}
	r := RecordedInput{Keys: f.Keys, Buttons: f.Buttons, MousePos: f.MousePos, PressPos: f.PressPos, ReleasePos: f.ReleasePos, MouseDelta: f.MouseDelta, Wheel: f.Wheel, WheelPrecise: f.WheelPrecise, Touch: f.Touch, PointerCancelled: f.PointerCancelled, WheelFlipped: f.WheelFlipped, Mods: f.Mods, PressOrder: s.keyOrder, Sequence: s.sequence}
	for i, p := range s.pads {
		r.Pads[i] = RecordedPad{p.on, p.generation, p.order, p.buttons, p.axes}
	}
	return r, nil
}

func (r *RecordedInput) Input() (State, error) {
	invalid := errors.New("invalid controls in Play recording")
	finite := func(f float32) bool { return !math.IsInf(float64(f), 0) && !math.IsNaN(float64(f)) }
	for _, v := range []mathx.Vec2{r.MousePos, r.PressPos, r.ReleasePos, r.MouseDelta, r.Wheel, r.WheelPrecise} {
		if !finite(v.X) || !finite(v.Y) {
			return State{}, invalid
		}
	}
	if r.Mods & ^(ModShift|ModCtrl|ModAlt|ModSuper|ModCaps|ModNum) != 0 {
		return State{}, invalid
	}
	for _, b := range r.Buttons {
		if b & ^(flagDown|flagPressed|flagReleased|flagRepeat) != 0 {
			return State{}, invalid
		}
	}
	s := State{keyOrder: r.PressOrder, sequence: r.Sequence, f: Frame{Keys: r.Keys, Buttons: r.Buttons, MousePos: r.MousePos, PressPos: r.PressPos, ReleasePos: r.ReleasePos, MouseDelta: r.MouseDelta, Wheel: r.Wheel, WheelPrecise: r.WheelPrecise, WheelFlipped: r.WheelFlipped, Touch: r.Touch, PointerCancelled: r.PointerCancelled, Mods: r.Mods}}
	for i, p := range r.Pads {
		for _, axis := range p.Axes {
			if !finite(axis) || axis < -1 || axis > 1 {
				return State{}, invalid
			}
		}
		for _, b := range p.Buttons {
			if b & ^(padDown|padPressed|padReleased) != 0 {
				return State{}, invalid
			}
		}
		if p.Connected && p.Generation == 0 {
			return State{}, invalid
		}
		s.pads[i] = pad{on: p.Connected, id: uint32(i + 1), generation: p.Generation, order: p.Order, buttons: p.Buttons, axes: p.Axes}
		s.padSequence = max(s.padSequence, p.Generation)
	}
	return s, nil
}
