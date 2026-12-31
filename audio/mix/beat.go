package mix

import (
	"math"
	"math/bits"
)

// BeatGrid counts one denominator note per beat. At 6/8 the BPM refers to eighth notes.
type BeatGrid struct {
	Rate     int
	MilliBPM int
	Beats    int
	Unit     int
	First    uint64
}

// Next returns the first beat or bar on or after the request, rounding once from the downbeat.
func (g BeatGrid) Next(request uint64, bar bool) (uint64, bool) {
	if g.Rate < 8000 || g.Rate > 384000 || g.MilliBPM < 1000 || g.MilliBPM > 1000000 || g.Beats < 1 || g.Beats > 64 || g.Unit < 1 || g.Unit > 64 || g.Unit&(g.Unit-1) != 0 {
		return 0, false
	}
	if request <= g.First {
		return g.First, true
	}
	num, den := uint64(g.Rate)*60000, uint64(g.MilliBPM)
	if bar {
		num *= uint64(g.Beats)
	}
	hi, lo := bits.Mul64(request-g.First, den)
	index, rem := bits.Div64(hi, lo, num)
	if rem > den/2 {
		index++
	}
	hi, lo = bits.Mul64(index, num)
	lo, c := bits.Add64(lo, den/2, 0)
	hi += c
	if hi >= den {
		return 0, false
	}
	delta, _ := bits.Div64(hi, lo, den)
	if delta > math.MaxUint64-g.First {
		return 0, false
	}
	return g.First + delta, true
}
