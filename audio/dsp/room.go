package dsp

import (
	"errors"
	"math"
)

// Room uses seconds for pre-delay and RT60. Size, damping, width and wet gain are linear [0,1].
type Room struct {
	PreDelay, Decay, Damping, Size, Width, Wet float32
}

func RoomPreset(id string) (Room, bool) {
	switch id {
	case "bypass":
		return Room{}, true
	case "small":
		return Room{.006, .52, .65, .16, .64, .38}, true
	case "hall":
		return Room{.036, 3.4, .34, 1, 1, .55}, true
	case "tunnel":
		return Room{.082, 2.3, .48, .61, .28, .67}, true
	}
	return Room{}, false
}

func (r Room) Valid() bool {
	if r == (Room{}) {
		return true
	}
	return r.PreDelay >= 0 && r.PreDelay <= .25 && r.Decay >= .1 && r.Decay <= 8 && r.Damping >= 0 && r.Damping <= 1 &&
		r.Size >= 0 && r.Size <= 1 && r.Width >= 0 && r.Width <= 1 && r.Wet >= 0 && r.Wet <= 1
}

type tap struct {
	buf              []float32
	head             int
	feedback, filter float32
}

// Reverb has four delay lines, an orthogonal feedback matrix and independent pre-delay.
type Reverb struct {
	lines               [4]tap
	pre                 []float32
	head                int
	pole, spread, level float32
	tail, remaining     int
}

func NewReverb(r Room, rate int) (*Reverb, error) {
	if !r.Valid() || rate < 8000 || rate > 192000 {
		return nil, errors.New("audio: invalid room or sample rate")
	}
	if r.Wet == 0 {
		return nil, nil
	}
	count := int(math.Round(float64(r.PreDelay) * float64(rate)))
	q := &Reverb{pre: make([]float32, 2*count), pole: .93 * r.Damping, spread: r.Width, level: r.Wet * .5,
		tail: count + int((float64(r.Decay)*2+.25)*float64(rate))}
	for i, sec := range [...]float64{.0293, .0337, .0411, .0479} {
		size := int(math.Round((.25+.75*float64(r.Size))*sec*float64(rate))) | 1
		gain := math.Pow(.001, float64(size)/(float64(rate)*float64(r.Decay)))
		q.lines[i] = tap{buf: make([]float32, size), feedback: float32(gain)}
	}
	return q, nil
}

func (q *Reverb) Active() bool { return q != nil && q.remaining > 0 }

func limited(x float32) float32 {
	if !(x > 1e-18 || x < -1e-18) || x > math.MaxFloat32 || x < -math.MaxFloat32 {
		return 0
	}
	return min(max(x, -16), 16)
}

// Process returns the wet signal only. A nil processor is a dry bypass.
func (q *Reverb) Process(l, r float32) (float32, float32) {
	if q == nil {
		return 0, 0
	}
	l, r = limited(l), limited(r)
	if l != 0 || r != 0 {
		q.remaining = q.tail
	} else if q.remaining == 0 {
		return 0, 0
	} else {
		q.remaining--
	}
	if len(q.pre) > 0 {
		p := q.head
		l, q.pre[p] = q.pre[p], l
		r, q.pre[p+1] = q.pre[p+1], r
		q.head += 2
		if q.head == len(q.pre) {
			q.head = 0
		}
	}
	var sum float32
	for i := range q.lines {
		d := &q.lines[i]
		x := d.buf[d.head]
		d.filter = limited(x + (d.filter-x)*q.pole)
		sum += d.filter
	}
	sum *= .5
	// I - 2uuᵀ with u = (1,1,1,1)/2 preserves energy before attenuation.
	input := [4]float32{l, r, -r, l}
	for i := range q.lines {
		d := &q.lines[i]
		d.buf[d.head] = limited(.5*input[i] + (d.filter-sum)*d.feedback)
		d.head++
		if d.head == len(d.buf) {
			d.head = 0
		}
	}
	a := q.lines[0].filter + q.lines[2].filter
	b := q.lines[1].filter + q.lines[3].filter
	mid, side := q.level*(a+b), q.level*q.spread*(a-b)
	return mid + side, mid - side
}
