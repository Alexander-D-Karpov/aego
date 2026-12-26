package mix

import (
	"math"
	"testing"
)

func TestBeatGridBoundaries(t *testing.T) {
	g := BeatGrid{48000, 120000, 4, 4, 0}
	for _, tc := range []struct {
		in   uint64
		bar  bool
		want uint64
	}{{0, true, 0}, {1, false, 24000}, {60000, true, 96000}, {60000, false, 72000}, {96000, true, 96000}, {96001, true, 192000}} {
		got, ok := g.Next(tc.in, tc.bar)
		if !ok || got != tc.want {
			t.Fatal(tc, got, ok)
		}
	}
	if _, ok := g.Next(math.MaxUint64, true); ok {
		t.Fatal("overflow")
	}
	for _, bad := range []BeatGrid{{}, {48000, 0, 4, 4, 0}, {48000, 120000, 0, 4, 0}, {44100, 151000, 6, 3, 0}} {
		if _, ok := bad.Next(0, false); ok {
			t.Fatal(bad)
		}
	}
	g = BeatGrid{44100, 137325, 6, 8, 197}
	for _, bar := range []bool{false, true} {
		step := 44100.0 * 60000 / 137325
		if bar {
			step *= 6
		}
		for _, i := range []uint64{1, 2, 5, 21, 91, 8191, 1000001, 30000001} {
			want := 197 + uint64(math.Round(float64(i)*step))
			for _, in := range []uint64{want - 1, want, want - 546} {
				if got, ok := g.Next(in, bar); !ok || got != want {
					t.Fatal(i, in, got, want)
				}
			}
		}
	}
}
