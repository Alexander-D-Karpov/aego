package mix

import (
	"errors"
	"sync/atomic"

	"go.akarpov.ru/aego/modules/audio/core/dsp"
)

type spanPCM struct {
	at     int64
	frames int
}

// OutputTap has one consumer. Missing and late device blocks become silence at their original positions.
type OutputTap struct {
	m          *Mixer
	rate       int
	audio      *Ring
	spans      *spsc[spanPCM]
	written    int64
	dropped    atomic.Uint64
	changed    atomic.Bool
	pending    spanPCM
	read       int64
	correction float64
	scratch    []float32
}

func (m *Mixer) TapOutput(capacity int) (*OutputTap, error) {
	if capacity < 1 || capacity > 1<<20 {
		return nil, errors.New("mix: capture requires 1 to 1048576 stereo frames")
	}
	t := &OutputTap{scratch: make([]float32, 2*maxPacedInput), m: m, rate: m.SampleRate(), audio: NewRing(capacity, 2), spans: newSPSC[spanPCM](min(8192, capacity))}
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

// ReadyPCM reports whether complete device blocks cover the next frames without advancing the cursor.
func (t *OutputTap) ReadyPCM(frames int) bool {
	end := t.pending.at + int64(t.pending.frames)
	if tail := t.spans.tail.Load(); tail != t.spans.head.Load() {
		last := t.spans.buf[(tail-1)&t.spans.mask]
		end = last.at + int64(last.frames)
	}
	return frames <= 0 || end-t.read >= int64(frames)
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

const maxPacedInput = 2048 + 256

// ReadPaced converts one stereo block to the capture clock. The reserve is the time
// remaining between the block end and the last observed presentation, in frames.
func (t *OutputTap) ReadPaced(dst []float32, reserve int) int {
	n := len(dst) / 2
	if n < 16 || n > 2048 || len(dst)%2 != 0 || reserve < 0 || reserve > t.audio.Cap() {
		return t.Read(dst)
	}
	// Smooth callback jitter while correcting steady drift. Never stretch a lost device.
	delta := t.audio.Len() - n - reserve
	if delta > t.rate/2 || delta < -t.rate/2 || t.changed.Load() {
		t.correction = 0
		return t.Read(dst)
	}
	ratio := float64(delta) / float64(max(1024, t.rate/6))
	t.correction += 0.25 * (min(0.125, max(-0.125, ratio)) - t.correction)
	extra := int(float64(n) * t.correction)
	if extra == 0 {
		return t.Read(dst)
	}
	count := n + extra
	src := t.scratch[:2*count]
	missing := t.Read(src)
	for i := range n {
		pos := float64(i) * float64(count) / float64(n)
		j := int(pos)
		prev, next, last := max(0, j-1), min(count-1, j+1), min(count-1, j+2)
		for c := range 2 {
			dst[i*2+c] = dsp.Hermite(src[2*prev+c], src[2*j+c], src[2*next+c], src[2*last+c], float32(pos-float64(j)))
		}
	}
	return (missing*n + count - 1) / count
}
