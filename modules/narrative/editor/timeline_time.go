package editor

import (
	"math"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/sequence"
)

func (v *timeline) seek(t media.Tick) {
	v.playing = false
	v.cursor = min(v.program.Duration(), max(0, t))
	if v.cursor < v.offset || v.cursor-v.offset > v.span {
		v.offset = max(0, min(v.program.Duration()-v.span, v.cursor-v.span/2))
	}
}

func (v *timeline) advance(now float64) {
	if !v.playing {
		return
	}
	length := v.to - v.from
	elapsed := max(0, (now-v.start)*float64(media.Second))
	if length <= 0 || !(elapsed < float64(math.MaxInt64)) {
		v.seek(v.from)
		return
	}
	d := media.Tick(math.Round(elapsed))
	if d < v.to-v.anchor {
		v.cursor = v.anchor + d
		return
	}
	if !v.repeat {
		v.seek(v.to)
		return
	}
	v.cursor = v.from + (d-(v.to-v.anchor))%length
}

func (v *timeline) toggle(now float64) {
	v.playing = !v.playing
	if v.playing {
		if v.cursor < v.from || v.cursor >= v.to {
			v.cursor = v.from
		}
		v.anchor, v.start = v.cursor, now
	}
}

func (v *timeline) step(dir int64) {
	rate := v.program.Rate()
	frame, err := rate.Nearest(v.cursor)
	if err != nil {
		return
	}
	at, err := rate.At(frame)
	if err != nil {
		return
	}
	if dir < 0 && at >= v.cursor || dir > 0 && at <= v.cursor {
		frame += dir
	}
	if next, err := rate.At(frame); err == nil {
		v.seek(next)
	}
}

// Locate a source key in the first cycle by inverting the clip's exact time mapping.
func keyTick(w sequence.Window, at media.Tick) (media.Tick, bool) {
	if at < w.In || w.Loop != 0 && at >= w.Loop {
		return 0, false
	}
	w.Loop = 0
	lo, hi := w.Start, w.End
	for lo < hi {
		mid := lo + (hi-lo)/2
		s, err := w.Sample(mid)
		if err != nil {
			return 0, false
		}
		if s >= at {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	if lo == w.End {
		if lo == math.MaxInt64 {
			return 0, false
		}
		w.End++
		s, err := w.Sample(lo)
		if err != nil || s != at {
			return 0, false
		}
	}
	return lo, true
}

func (v *timeline) jump(next, marker bool) {
	best := media.Tick(0)
	if next {
		best = v.program.Duration()
	}
	see := func(t media.Tick) {
		if next && t > v.cursor && t < best || !next && t < v.cursor && t > best {
			best = t
		}
	}
	if marker {
		for _, n := range v.markers {
			see(tickOf(n, "at"))
		}
	} else if lane := v.track(v.active); lane != nil {
		for _, c := range lane.clips {
			for _, k := range c.Keys {
				if t, ok := keyTick(c.Window, k.At); ok {
					see(t)
				}
			}
		}
	}
	v.seek(best)
}

func scaledTicks(span media.Tick, ratio float64) media.Tick {
	n := math.Round(float64(span) * ratio)
	if n >= math.MaxInt64 {
		return math.MaxInt64
	}
	if n <= math.MinInt64 {
		return math.MinInt64
	}
	return media.Tick(n)
}

func (v *timeline) zoom(ratio, steps float64) {
	anchor := min(v.span, scaledTicks(v.span, ratio))
	duration := v.program.Duration()
	// At maximum zoom, a 48 kHz sample occupies several screen pixels.
	v.span = min(duration, max(1, scaledTicks(v.span, math.Pow(1.3, -steps))))
	v.offset = min(duration-v.span, max(0, v.offset+anchor-min(v.span, scaledTicks(v.span, ratio))))
}

func (v *timeline) reveal(id string) bool {
	v.refresh()
	if v.source == nil {
		return false
	}
	if l, c := v.clip(id); c != nil {
		v.choose(c.ID, false)
		v.seek(c.Window.Start)
		id = attr(l.node)
	}
	for i, l := range v.tracks {
		if attr(l.node) == id {
			v.active, v.scroll = id, i
			return true
		}
	}
	for _, n := range v.markers {
		if attr(n) == id {
			v.seek(tickOf(n, "at"))
			return true
		}
	}
	return false
}
