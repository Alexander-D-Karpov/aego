package dsp

import (
	"math"
	"testing"
)

func TestRoomImpulse(t *testing.T) {
	for _, rate := range []int{44100, 48000, 96000} {
		last := -1
		for _, name := range []string{"bypass", "small", "hall", "tunnel"} {
			r, ok := RoomPreset(name)
			q, err := NewReverb(r, rate)
			if !ok || err != nil {
				t.Fatal(name, err)
			}
			first := -1
			var peak, left, right, diff float64
			var energy [4]float64
			for i := 0; i < rate*9; i++ {
				x := float32(0)
				if i == 0 {
					x = .75
				}
				a, b := q.Process(x, x)
				l, z := float64(a), float64(b)
				p := max(math.Abs(l), math.Abs(z))
				if !(p <= 1) {
					t.Fatalf("%s at %d: %g", name, i, p)
				}
				if p > 0 && first < 0 {
					first = i
				}
				peak = max(peak, p)
				left += l * l
				right += z * z
				diff += (l - z) * (l - z)
				energy[min(i*2/rate, 3)] += l*l + z*z
			}
			if name == "bypass" {
				if first != -1 || q != nil {
					t.Fatal("dry bypass produced a tail")
				}
				continue
			}
			t.Logf("rate=%d room=%s first=%d peak=%.6g L/R=%.4g energy=%.5g", rate, name, first, peak, left/right, energy)
			if first <= last || first < int(float64(r.PreDelay)*float64(rate)) || q.Active() || diff == 0 || min(left, right) <= 0 || left > 100*right || right > 100*left || energy[0] <= energy[1] || energy[1] <= energy[2] || energy[3] >= energy[1] {
				t.Fatal(name, first, energy)
			}
			last = first
		}
	}
}
func TestRoomLimits(t *testing.T) {
	for _, r := range []Room{{Decay: .5, Damping: float32(math.NaN())}, {PreDelay: 1}, {Decay: 9}, {Width: -1}, {Wet: 2}} {
		if _, err := NewReverb(r, 48000); err == nil {
			t.Fatal(r)
		}
	}
	r, _ := RoomPreset("small")
	q, _ := NewReverb(r, 48000)
	for range 20000 {
		a, b := q.Process(float32(math.Inf(1)), float32(math.NaN()))
		if a != 0 || b != 0 {
			t.Fatal(a, b)
		}
	}
}
