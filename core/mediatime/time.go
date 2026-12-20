// Package mediatime converts absolute frame, sample and timestamp positions without float drift.
package mediatime

import (
	"errors"
	"math"
	"math/bits"
)

// Tick is a point on a timeline or a signed offset on that timeline.
type Tick int64

// Second divides exactly into 44.1, 48 and 96 kHz samples and 24000/1001 or 30000/1001 fps frames.
const Second Tick = 70_560_000
const Millisecond = Second / 1000

// Rate is the number of units per second, for example Rate{30000,1001}.
type Rate struct{ Num, Den uint32 }

var (
	ErrRate     = errors.New("media rate must have a positive numerator and denominator")
	ErrOverflow = errors.New("media position exceeds signed 64-bit range")
)

// At rounds an absolute boundary to the closest tick. Exact halves round away from zero.
func (r Rate) At(index int64) (Tick, error) {
	v, err := Rescale(index, int64(Second)*int64(r.Den), int64(r.Num))
	return Tick(v), err
}

// Nearest returns a sample or frame index, not an elapsed duration.
func (r Rate) Nearest(t Tick) (int64, error) {
	return Rescale(int64(t), int64(r.Num), int64(Second)*int64(r.Den))
}

func (r Rate) Snap(t Tick) (Tick, error) {
	i, err := r.Nearest(t)
	if err != nil {
		return 0, err
	}
	return r.At(i)
}

// Rescale computes round(position * numerator / denominator) with a 128-bit intermediate.
func Rescale(position, numerator, denominator int64) (int64, error) {
	if numerator < 1 || denominator < 1 {
		return 0, ErrRate
	}
	x, d := uint64(position), uint64(denominator)
	if position < 0 {
		x = -x
	}
	hi, lo := bits.Mul64(x, uint64(numerator))
	if hi >= d {
		return 0, ErrOverflow
	}
	q, r := bits.Div64(hi, lo, d)
	if q > 1<<63 {
		return 0, ErrOverflow
	}
	if r >= d-r {
		q++
	}
	if position < 0 {
		if q > 1<<63 {
			return 0, ErrOverflow
		}
		return -int64(q), nil
	}
	if q > math.MaxInt64 {
		return 0, ErrOverflow
	}
	return int64(q), nil
}

func (t Tick) Add(d Tick) (Tick, error) {
	sum := t + d
	if d > 0 && sum < t || d < 0 && sum > t {
		return 0, ErrOverflow
	}
	return sum, nil
}
