package mix

import (
	"errors"
	"sync/atomic"
)

type spanPCM struct {
	at     int64
	frames int
}

// OutputTap has one consumer. Missing and late device blocks become silence at their original positions.
type OutputTap struct {
	m       *Mixer
	rate    int
	audio   *Ring
	spans   *spsc[spanPCM]
	written int64
	dropped atomic.Uint64
	changed atomic.Bool
	pending spanPCM
	read    int64
}

func (m *Mixer) TapOutput(capacity int) (*OutputTap, error) {
	if capacity < 1 || capacity > 1<<20 {
		return nil, errors.New("mix: capture requires 1 to 1048576 stereo frames")
	}
	t := &OutputTap{m: m, rate: m.SampleRate(), audio: NewRing(capacity, 2), spans: newSPSC[spanPCM](min(8192, capacity))}
	if !m.tap.CompareAndSwap(nil, t) {
		return nil, errors.New("mix: output is already being recorded")
	}
	return t, nil
}

func (t *OutputTap) Stop()             { t.m.tap.CompareAndSwap(t, nil) }
func (t *OutputTap) SampleRate() int   { return t.rate }
func (t *OutputTap) RateChanged() bool { return t.changed.Load() }
func (t *OutputTap) Dropped() uint64   { return t.dropped.Load() }

func (t *OutputTap) push(pcm []float32) {
	n := len(pcm) / 2
	if n == 0 {
		return
	}
	start := t.written
	t.written += int64(n)
	if t.m.SampleRate() != t.rate {
		t.changed.Store(true)
	}
	if t.changed.Load() || t.spans.len() == len(t.spans.buf) {
		t.dropped.Add(uint64(n))
		return
	}
	wrote := t.audio.Write(pcm)
	if wrote > 0 {
		t.spans.push(spanPCM{at: start, frames: wrote})
	}
	t.dropped.Add(uint64(n - wrote))
}

// Discard advances the capture cursor without copying output during a long pause.
func (t *OutputTap) Discard(frames int64) {
	if frames > 0 {
		t.read += frames
	}
}

// Read advances by len(dst)/2 frames and returns how many frames were filled with silence.
func (t *OutputTap) Read(dst []float32) int {
	clear(dst)
	missing := 0
	for len(dst) >= 2 {
		if t.pending.frames == 0 {
			var ok bool
			if t.pending, ok = t.spans.pop(); !ok {
				n := len(dst) / 2
				t.read += int64(n)
				return missing + n
			}
		}
		r := &t.pending
		if r.at < t.read {
			n := t.audio.Discard(min(int64(r.frames), t.read-r.at))
			r.frames -= int(n)
			r.at += n
			continue
		}
		if r.at > t.read {
			n := min(int64(len(dst)/2), r.at-t.read)
			dst = dst[2*n:]
			t.read += n
			missing += int(n)
			continue
		}
		n := t.audio.Read(dst[:2*min(r.frames, len(dst)/2)])
		dst = dst[n*2:]
		t.read += int64(n)
		r.at += int64(n)
		r.frames -= n
	}
	return missing
}
