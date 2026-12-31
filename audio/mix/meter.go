package mix

import (
	"math"
	"sync/atomic"
)

// BusStats describes the last output block. Channels are ordered left, right.
type BusStats struct {
	Peak, RMS [2]float32
	Voices    int
	Overload  bool
	Layers    [4]float32
}

type meter struct {
	seq       atomic.Uint32
	peak, rms [2]atomic.Uint32
	layers    [4]atomic.Uint32
	voices    atomic.Int32
	overload  atomic.Bool
}

func (m *Mixer) Stats(i int) BusStats {
	if i < 0 || i >= len(m.buses) {
		return BusStats{}
	}
	return m.buses[i].meter.read()
}

func (s *meter) read() BusStats {
	var got BusStats
	for {
		n := s.seq.Load()
		if n&1 != 0 {
			continue
		}
		for i := range got.Peak {
			got.Peak[i] = math.Float32frombits(s.peak[i].Load())
			got.RMS[i] = math.Float32frombits(s.rms[i].Load())
		}
		for i := range got.Layers {
			got.Layers[i] = math.Float32frombits(s.layers[i].Load())
		}
		got.Voices = int(s.voices.Load())
		got.Overload = s.overload.Load()
		if n == s.seq.Load() {
			return got
		}
	}
}

func (s *meter) store(v BusStats) {
	s.seq.Add(1)
	for i := range v.Peak {
		s.peak[i].Store(math.Float32bits(v.Peak[i]))
		s.rms[i].Store(math.Float32bits(v.RMS[i]))
	}
	for i := range v.Layers {
		s.layers[i].Store(math.Float32bits(v.Layers[i]))
	}
	s.voices.Store(int32(v.Voices))
	s.overload.Store(v.Overload)
	s.seq.Add(1)
}

func (b *bus) levels(v BusStats) {
	v.Layers = [4]float32{b.user, b.session, b.world, b.automation.value}
	v.Voices = b.voices
	b.meter.store(v)
}
