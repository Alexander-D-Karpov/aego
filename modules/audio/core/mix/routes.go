package mix

import (
	"errors"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/modules/audio/core/dsp"
)

const (
	MaxBuses = 64
	MaxSends = 64
	MaxRooms = 8
)

// Send is a parallel tap, pre or post automation. Zero Room passes a dry copy to To.
type Send struct {
	To   string
	Pre  bool
	Gain float32
	Room dsp.Room
}

type ramp struct {
	value, target, delta float32
	left                 int
}

func (r *ramp) to(gain float32, n int) {
	if gain == r.target {
		return
	}
	r.target = gain
	r.left = max(n, 1)
	r.delta = (gain - r.value) / float32(r.left)
}

func (r *ramp) next() float32 {
	if r.left > 0 {
		r.left--
		r.value += r.delta
		if r.left == 0 {
			r.value = r.target
		}
	}
	return r.value
}

type route struct {
	to          int
	pre         bool
	room        dsp.Room
	fx          *dsp.Reverb
	level, gate ramp
}

// ValidateBuses checks the graph without allocating the delay lines or starting a mixer.
func ValidateBuses(descs []BusDesc) error {
	if len(descs) > MaxBuses {
		return errors.New("mix: too many buses")
	}
	var m Mixer
	if err := m.initBuses(descs); err != nil {
		return err
	}
	return m.initRoutes(descs, false)
}

func (m *Mixer) initRoutes(descs []BusDesc, prepare bool) error {
	var count, rooms int
	var targets [MaxBuses][]int
	var nDuck int
	for i, d := range descs {
		if len(d.Sends) > MaxSends-count {
			return errors.New("mix: too many sends")
		}
		count += len(d.Sends)
		if d.Duck != nil {
			if err := m.newDucker(i, d.Duck); err != nil {
				return err
			}
			j := m.buses[i].duck.source
			targets[j] = append(targets[j], i)
			m.buses[j].detector = true
			nDuck++
		}
		b := &m.buses[i]
		seen := map[int]bool{}
		for _, s := range d.Sends {
			j, ok := m.byID[s.To]
			if !ok || seen[j] || i == j || b.parent == j {
				return fmt.Errorf("mix: invalid or duplicate route %s -> %s", d.ID, s.To)
			}
			if !(s.Gain >= 0 && s.Gain <= 1) || !s.Room.Valid() {
				return fmt.Errorf("mix: invalid send parameters on %s", d.ID)
			}
			seen[j] = true
			if s.Room.Wet > 0 {
				rooms++
			}
			b.sends = append(b.sends, route{to: j, pre: s.Pre, room: s.Room, level: ramp{value: s.Gain, target: s.Gain}, gate: ramp{value: 1, target: 1}})
		}
	}
	if count+nDuck == 0 {
		return nil
	}
	if rooms > MaxRooms {
		return errors.New("mix: too many room processors")
	}
	// Start with the original stable leaf order. Every bus must precede all of its destinations.
	pending := make([]int, len(descs))
	for i := range m.buses {
		b := &m.buses[i]
		if b.parent >= 0 {
			pending[b.parent]++
		}
		for _, s := range b.sends {
			pending[s.to]++
		}
		for _, target := range targets[i] {
			pending[target]++
		}
	}
	order := make([]int, 0, len(descs))
	for len(order) < len(descs) {
		i := slices.IndexFunc(m.order, func(i int) bool { return pending[i] == 0 })
		if i < 0 {
			return errors.New("mix: cycle in bus outputs, sends or sidechains")
		}
		j := m.order[i]
		pending[j] = -1
		order = append(order, j)
		b := &m.buses[j]
		if b.parent >= 0 {
			pending[b.parent]--
		}
		for _, s := range b.sends {
			pending[s.to]--
		}
		for _, target := range targets[j] {
			pending[target]--
		}
	}
	m.order = order
	if !prepare {
		return nil
	}
	m.discard = make([]float32, 2*m.cfg.Block)
	return m.prepareRooms(m.cfg.SampleRate)
}

// Reopening a device rebuilds rate-dependent lines with the audio pump stopped.
func (m *Mixer) prepareRooms(rate int) error {
	for i := range m.buses {
		if d := m.buses[i].duck; d != nil {
			d.setRate(rate)
		}
		for j := range m.buses[i].sends {
			s := &m.buses[i].sends[j]
			if s.room.Wet == 0 {
				continue
			}
			fx, err := dsp.NewReverb(s.room, rate)
			if err != nil {
				return err
			}
			s.fx = fx
		}
	}
	return nil
}

func (m *Mixer) SetSend(from, to int, gain, fade float32) bool {
	if from < 0 || from >= len(m.buses) || !(gain >= 0 && gain <= 1 && fade >= 0 && fade <= 60) {
		return false
	}
	for j := range m.buses[from].sends {
		if m.buses[from].sends[j].to == to {
			return m.cmds.Push(Command{Kind: CmdSend, Bus: int32(from), Frame: int64(to), Gain: gain, Fade: fade})
		}
	}
	return false
}

func (m *Mixer) setSend(c *Command) {
	if c.Bus < 0 || int(c.Bus) >= len(m.buses) || !(c.Gain >= 0 && c.Gain <= 1 && c.Fade >= 0 && c.Fade <= 60) {
		return
	}
	sends := m.buses[c.Bus].sends
	for j := range sends {
		if int64(sends[j].to) == c.Frame {
			sends[j].level.to(c.Gain, int(m.seconds(c.Fade, busRamp)))
			return
		}
	}
}

// Even pre-fader sends and an existing tail respect user mute on the entire source path.
func (m *Mixer) prepareSends(i, frames int) bool {
	b := &m.buses[i]
	gate := float32(1)
	if !m.signalAllowed(i) {
		gate = 0
	}
	active := b.live
	for j := range b.sends {
		s := &b.sends[j]
		s.gate.to(gate, int(m.seconds(0, busRamp)))
		active = active || !m.paused && s.fx.Active()
	}
	if !active {
		b.pre.skip(frames)
		for j := range b.sends {
			b.sends[j].level.skip(frames)
			b.sends[j].gate.skip(frames)
		}
		return false
	}
	for j := range b.sends {
		m.buses[b.sends[j].to].live = true
	}
	return true
}

// Match the per-sample rounding of an active route, including interrupted fades.
func (r *ramp) skip(n int) {
	if r.left <= n {
		r.value, r.left = r.target, 0
		return
	}
	for range n {
		r.next()
	}
}

func (m *Mixer) sendFrame(b *bus, at int, l, r float32) {
	g := b.pre.next()
	for j := range b.sends {
		s := &b.sends[j]
		a, z := l, r
		if s.pre {
			a, z = b.acc[at]*g, b.acc[at+1]*g
		}
		level, gate := s.level.next(), s.gate.next()
		a, z = a*level, z*level
		if s.fx != nil {
			if s.gate.target == 0 {
				a, z = 0, 0
			}
			a, z = s.fx.Process(a, z)
		} else if s.room.Decay > 0 {
			// A silent wet return must not become a dry parallel path.
			continue
		}
		dst := m.buses[s.to].acc
		dst[at] += gate * a
		dst[at+1] += gate * z
	}
}

// An interrupted automation curve starts at the last sample, independently of mute and volume ramps.
type envelope struct {
	start, value, target float32
	age, frames          int
	smooth               bool
}

func (e *envelope) to(target float32, frames int, smooth bool) {
	if target == e.target {
		return
	}
	e.start, e.target, e.frames, e.age, e.smooth = e.value, target, max(frames, 1), 0, smooth
}

func (e *envelope) advance(n int) float32 {
	if e.age >= e.frames || n <= 0 {
		return e.value
	}
	if n >= e.frames-e.age {
		e.age, e.value = e.frames, e.target
		return e.value
	}
	e.age += n
	t := float32(e.age) / float32(e.frames)
	if e.smooth {
		t = t * t * (3 - 2*t)
	}
	e.value = e.start + (e.target-e.start)*t
	return e.value
}
