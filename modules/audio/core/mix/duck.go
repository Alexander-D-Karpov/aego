package mix

import (
	"errors"
	"math"
	"sync/atomic"
)

// Ducking multiplies the target by Gain while the post-fader source is audible.
type Ducking struct {
	Source                      string
	Gain, Attack, Hold, Release float32
}

type ducker struct {
	source                int
	settings              Ducking
	enabled, triggered    bool
	envelope              ramp
	hold, attack, release int
	remaining             int
	current, left         atomic.Uint32
}

func (m *Mixer) newDucker(i int, c *Ducking) error {
	j, ok := m.byID[c.Source]
	if !ok || i == j || !(c.Gain >= 0 && c.Gain <= 1 && c.Attack >= 0 && c.Attack <= 5 && c.Hold >= 0 && c.Hold <= 5 && c.Release >= 0 && c.Release <= 10) {
		return errors.New("mix: invalid ducking source or settings on " + m.buses[i].id)
	}
	d := &ducker{source: j, settings: *c, enabled: true, envelope: ramp{value: 1, target: 1}}
	d.current.Store(math.Float32bits(1))
	m.buses[i].duck = d
	return nil
}

func (d *ducker) setRate(rate int) {
	d.attack = max(1, int(d.settings.Attack*float32(rate)))
	d.hold = int(d.settings.Hold * float32(rate))
	d.release = max(1, int(d.settings.Release*float32(rate)))
	d.remaining = min(d.remaining, d.hold)
}

func (m *Mixer) SetDucking(bus int, enabled bool) bool {
	return bus >= 0 && bus < len(m.buses) && m.buses[bus].duck != nil && m.cmds.Push(Command{Kind: CmdDuck, Bus: int32(bus), Flag: enabled})
}

// DuckLevel returns the actual multiplier and the remaining hold in output samples.
func (m *Mixer) DuckLevel(bus int) (float32, int) {
	if bus < 0 || bus >= len(m.buses) || m.buses[bus].duck == nil {
		return 1, 0
	}
	d := m.buses[bus].duck
	return math.Float32frombits(d.current.Load()), int(d.left.Load())
}

func (m *Mixer) signalAllowed(i int) bool {
	for j := i; j >= 0; j = m.buses[j].parent {
		b := &m.buses[j]
		if b.mute || !b.audible || b.session == 0 || b.user == 0 {
			return false
		}
	}
	return true
}

func (d *ducker) apply(m *Mixer) {
	src := &m.buses[d.source]
	d.triggered = d.enabled && src.live && m.signalAllowed(d.source)
	for j := src.parent; d.triggered && j >= 0; j = m.buses[j].parent {
		if m.buses[j].target == 0 || m.buses[j].automation.value == 0 && m.buses[j].automation.target == 0 {
			d.triggered = false
		}
	}
	if !d.enabled {
		d.remaining = 0
	}
}

func (d *ducker) next(m *Mixer, at int) float32 {
	active := false
	if d.triggered {
		src := m.buses[d.source].acc
		active = abs32(src[at]) > 1e-5 || abs32(src[at+1]) > 1e-5
	}
	if active {
		d.remaining = d.hold
		d.envelope.to(d.settings.Gain, d.attack)
	} else if d.remaining > 0 {
		d.remaining--
	} else {
		d.envelope.to(1, d.release)
	}
	return d.envelope.next()
}

func (d *ducker) publish() {
	d.current.Store(math.Float32bits(d.envelope.value))
	d.left.Store(uint32(d.remaining))
}
