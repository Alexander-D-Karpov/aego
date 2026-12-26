// Package sequence compiles cinematic tracks and resolves positions in edit and playback time.
package sequence

import (
	"errors"
	"math"
	"math/bits"

	media "go.akarpov.ru/aego/core/mediatime"
)

// Window maps [Start,End) to source ticks. Phase retains a fraction of a tick after an edit.
type Window struct {
	Start, End, In, Loop media.Tick
	Speed                media.Rate
	Phase                uint32
}

var (
	ErrWindow  = errors.New("sequence: invalid clip interval or source range")
	ErrOutside = errors.New("sequence: position outside clip")
)

func (w Window) Valid() error {
	if w.Start < 0 || w.End <= w.Start || w.In < 0 || w.Loop < 0 || w.Speed.Num == 0 || w.Phase >= w.Speed.Den {
		return ErrWindow
	}
	_, _, err := w.boundary(w.End)
	return err
}

// boundary permits the out point for editing, while Sample never renders it.
func (w Window) boundary(cursor media.Tick) (media.Tick, uint32, error) {
	if cursor < w.Start || cursor > w.End {
		return 0, 0, ErrOutside
	}
	n, d := uint64(w.Speed.Num), uint64(w.Speed.Den)
	if n == 0 || uint64(w.Phase) >= d || w.Start < 0 || w.In < 0 || w.Loop < 0 {
		return 0, 0, ErrWindow
	}
	hi, lo := bits.Mul64(uint64(cursor-w.Start), n)
	lo, carry := bits.Add64(lo, uint64(w.Phase), 0)
	hi += carry
	if hi >= d {
		return 0, 0, media.ErrOverflow
	}
	step, phase := bits.Div64(hi, lo, d)
	if step > math.MaxInt64-uint64(w.In) {
		return 0, 0, media.ErrOverflow
	}
	return w.In + media.Tick(step), uint32(phase), nil
}

// Sample uses the preceding source tick and applies looping after the absolute time conversion.
func (w Window) Sample(cursor media.Tick) (media.Tick, error) {
	if cursor >= w.End {
		return 0, ErrOutside
	}
	pos, _, err := w.boundary(cursor)
	if err == nil && w.Loop > 0 {
		pos %= w.Loop
	}
	return pos, err
}

func (w Window) Move(delta media.Tick) (Window, error) {
	start, err := w.Start.Add(delta)
	if err != nil {
		return w, err
	}
	end, err := w.End.Add(delta)
	if err != nil {
		return w, err
	}
	next := w
	next.Start, next.End = start, end
	if err := next.Valid(); err != nil {
		return w, err
	}
	return next, nil
}

func (w Window) Trim(start, end media.Tick) (Window, error) {
	if start < w.Start || end > w.End || end <= start {
		return w, ErrWindow
	}
	in, phase, err := w.boundary(start)
	if err != nil {
		return w, err
	}
	next := w
	next.Start, next.End, next.In, next.Phase = start, end, in, phase
	if err := next.Valid(); err != nil {
		return w, err
	}
	return next, nil
}

func (w Window) Split(cursor media.Tick) (Window, Window, error) {
	if cursor <= w.Start || cursor >= w.End {
		return w, Window{}, ErrOutside
	}
	right, err := w.Trim(cursor, w.End)
	if err != nil {
		return w, Window{}, err
	}
	left := w
	left.End = cursor
	return left, right, nil
}

func (w Window) Slip(delta media.Tick) (Window, error) {
	in, err := w.In.Add(delta)
	if err != nil {
		return w, err
	}
	next := w
	next.In = in
	if err := next.Valid(); err != nil {
		return w, err
	}
	return next, nil
}

func gcd(a, b uint64) uint64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// Stretch preserves both fractional source boundaries or rejects a rate that cannot be represented exactly.
func (w Window) Stretch(end media.Tick) (Window, error) {
	if end <= w.Start || w.Valid() != nil {
		return w, ErrWindow
	}
	a, b := uint64(w.End-w.Start), uint64(end-w.Start)
	n, d, phase := uint64(w.Speed.Num), uint64(w.Speed.Den), uint64(w.Phase)
	g := gcd(a, b)
	a, b = a/g, b/g
	g = gcd(n, b)
	n, b = n/g, b/g
	g = gcd(n, d)
	n, d = n/g, d/g
	g = gcd(a, d)
	a, d = a/g, d/g
	if a > math.MaxUint32/n || b > math.MaxUint32/d {
		return w, media.ErrOverflow
	}
	n, d = n*a, d*b
	phaseD := uint64(w.Speed.Den)
	g = gcd(phase, phaseD)
	phase, phaseD = phase/g, phaseD/g
	factor := phaseD / gcd(phaseD, d)
	if n*factor > math.MaxUint32 || d*factor > math.MaxUint32 {
		return w, media.ErrOverflow
	}
	next := w
	next.End = end
	next.Speed = media.Rate{Num: uint32(n * factor), Den: uint32(d * factor)}
	next.Phase = uint32(phase * (d * factor / phaseD))
	if err := next.Valid(); err != nil {
		return w, err
	}
	return next, nil
}
