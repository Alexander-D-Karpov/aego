package mix

import (
	"math"
	"testing"
)

func TestHermiteSpanMatchesPaddedSampler(t *testing.T) {
	for _, ch := range []int{1, 2} {
		for _, frames := range []int{1, 2, 3, 4, 5, 127, 1024} {
			for _, pitch := range []float32{.25, .87, 1.06, 1.7, 4} {
				for _, loop := range []bool{false, true} {
					pcm := sine(431, frames, ch, .75)
					if frames > 6 {
						pcm.LoopStart, pcm.LoopEnd = 3, int64(frames-2)
					}
					m := newMixer(t)
					m.Play(PlayParams{Memory: pcm, Loop: loop, Gain: .5, Pan: .33, Pitch: pitch, FadeIn: .002})
					m.Mix(nil)
					v := &m.voices[0]
					if v.mem != pcm {
						t.Fatal("voice missing")
					}
					ref := *v
					var out [2048]float32
					done := m.renderMemory(v, out[:], len(out)/2)
					end := false
					for f := range len(out) / 2 {
						i := int64(ref.pos)
						if !ref.loop && i >= ref.frames {
							end = true
							break
						}
						x := float32(ref.pos - float64(i))
						g := ref.next()
						for c, pan := range [2]float32{ref.gl, ref.gr} {
							want := ref.interpolate(i, c%ch, x) * g * pan
							if math.Float32bits(want+float32(0)) != math.Float32bits(out[2*f+c]) {
								t.Fatalf("channels=%d frames=%d pitch=%g loop=%v frame=%d ch=%d", ch, frames, pitch, loop, f, c)
							}
						}
						ref.pos += ref.step
						if ref.loop && ref.pos >= float64(ref.le) {
							ref.pos -= float64(ref.le - ref.ls)
						}
					}
					if end != done || ref.pos != v.pos || ref.gain != v.gain {
						t.Fatal("playhead or ramp divergence")
					}
				}
			}
		}
	}
}
