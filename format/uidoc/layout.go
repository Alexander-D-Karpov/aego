package uidoc

import (
	"math"

	"go.akarpov.ru/aego/core/mathx"
)

type Box struct {
	Bounds, Clip      mathx.Rect
	Visible, Enabled  bool
	PercentFallback   bool
	Mirrored          bool
	Extent, Scroll    mathx.Vec2
	first, next, last int
	flow              string
	intrinsic, shift  mathx.Vec2
	line              int
	lineH             float32
}

// Measure receives a negative width for natural width, then the resolved content width for height.
type Measure func(index int, width float32) mathx.Vec2

type Pass struct {
	Canvas, Safe, Output mathx.Rect
	Measure              Measure
	Scroll               func(int) mathx.Vec2
	Collapsed, Disabled  func(int) bool
	PixelScale           float32
	RTL                  bool
}

type layoutPass struct {
	*Template
	Pass
	boxes []Box
}

func intersect(a, b mathx.Rect) mathx.Rect {
	x, y := max(a.X, b.X), max(a.Y, b.Y)
	return mathx.Rect{X: x, Y: y, W: max(0, min(a.X+a.W, b.X+b.W)-x), H: max(0, min(a.Y+a.H, b.Y+b.H)-y)}
}

func (t *Template) Arrange(dst []Box, area mathx.Rect, scale float32) []Box {
	if !(scale > 0 && scale < 1<<20) || !validSize(area) {
		return dst[:0]
	}
	w, h := area.W/scale, area.H/scale
	canvas := mathx.Rect{X: (w - t.Root.Size.X) / 2, Y: (h - t.Root.Size.Y) / 2, W: t.Root.Size.X, H: t.Root.Size.Y}
	full := mathx.Rect{W: w, H: h}
	if t.Root.Scaling.Responsive {
		canvas = full
	}
	dst = t.Layout(dst, Pass{Canvas: canvas, Safe: full, Output: full, PixelScale: scale})
	transform := func(r mathx.Rect) mathx.Rect {
		return mathx.Rect{X: area.X + r.X*scale, Y: area.Y + r.Y*scale, W: r.W * scale, H: r.H * scale}
	}
	for i := range dst {
		dst[i].Bounds = transform(dst[i].Bounds)
		dst[i].Clip = transform(dst[i].Clip)
	}
	return dst
}

func (t *Template) Layout(dst []Box, in Pass) []Box {
	if len(t.Items) == 0 || !validSize(in.Output) {
		return dst[:0]
	}
	if cap(dst) < len(t.Items) {
		dst = make([]Box, len(t.Items))
	}
	dst = dst[:len(t.Items)]
	p := layoutPass{t, in, dst}
	for i := range t.Items {
		item := &t.Items[i]
		e := &item.Element
		b := &dst[i]
		*b = Box{first: -1, last: -1, next: -1, Visible: e.Visible && in.Canvas.W >= e.Layout.HideBelow && (p.Collapsed == nil || !p.Collapsed(i)), Enabled: e.Enabled && (p.Disabled == nil || !p.Disabled(i)), flow: e.Layout.Flow}
		if item.Parent >= 0 {
			parent := &dst[item.Parent]
			b.Visible = b.Visible && parent.Visible
			b.Enabled = b.Enabled && parent.Enabled
			if !b.Visible {
				continue
			}
			if parent.last < 0 {
				parent.first = i
			} else {
				dst[parent.last].next = i
			}
			parent.last = i
		}
		if b.flow == "row" && in.Canvas.W < e.Layout.ColumnBelow {
			b.flow = "column"
		}
	}
	for _, vertical := range [...]bool{false, true} {
		for i := len(dst) - 1; i >= 0; i-- {
			if dst[i].Visible {
				p.measure(i, vertical)
			}
		}
		if !dst[0].Visible {
			break
		}
		root := in.Canvas
		if !p.Items[0].Element.Layout.FullBleed {
			root = intersect(root, in.Safe)
		}
		p.free(0, root, vertical)
		for i := range dst {
			if dst[i].Visible && dst[i].first >= 0 {
				p.distribute(i, vertical)
				if !vertical && in.RTL {
					p.mirror(i)
				}
			}
		}
	}
	p.finish()
	return dst
}

func (p *layoutPass) axis(i int, y bool) (Axis, float32, float32, float32) {
	e := &p.Items[i].Element
	m := e.Layout.Margin
	if y {
		return e.Layout.Y, p.boxes[i].intrinsic.Y, m.Top, m.Bottom
	}
	return e.Layout.X, p.boxes[i].intrinsic.X, m.Left, m.Right
}

func constrain(a Axis, n float32) float32 {
	if !(n >= 0) {
		n = 0
	}
	if a.Max > 0 {
		n = min(n, a.Max)
	}
	return min(1<<24, max(a.Min, n))
}

func (p *layoutPass) measure(i int, y bool) {
	b := &p.boxes[i]
	e := &p.Items[i].Element
	l := &e.Layout
	pad := l.Padding
	a, _, _, _ := p.axis(i, y)
	natural := float32(0)
	if p.Measure != nil {
		if y {
			natural = p.Measure(i, max(0, b.Bounds.W-pad.Left-pad.Right)).Y
		} else {
			natural = p.Measure(i, -1).X
		}
	}
	var total, largest, line float32
	count := 0
	for j := b.first; j >= 0; j = p.boxes[j].next {
		ca, n, before, after := p.axis(j, y)
		if ca.Mode == "percent" && a.Mode == "auto" {
			b.PercentFallback = true
		}
		v := before + n + after
		if count > 0 {
			total += l.Gap
		}
		total += v
		count++
		if y && (b.flow == "grid" || b.flow == "row") {
			start := p.boxes[j].line
			if start == j && j != b.first {
				line += l.Gap
			}
			p.boxes[start].lineH = max(p.boxes[start].lineH, v)
			if next := p.boxes[j].next; next < 0 || p.boxes[next].line != start {
				line += p.boxes[start].lineH
			}
		}
		if b.flow == "" || b.flow == "free" || b.flow == "scroll" {
			if y {
				v += p.Items[j].Element.Bounds.Y
			} else {
				v += p.Items[j].Element.Bounds.X
			}
		}
		largest = max(largest, v)
	}
	switch {
	case b.flow == "column" && y || b.flow == "row" && !y:
		largest = total
	case (b.flow == "grid" || b.flow == "row") && y:
		largest = line
	case b.flow == "grid" && count > 0:
		cols := max(1, min(count, l.Columns))
		largest = max(l.MinColumn, largest)*float32(cols) + l.Gap*float32(cols-1)
	}
	n := max(natural, largest)
	fixed := e.Bounds.W
	if y {
		n += pad.Top + pad.Bottom
		fixed = e.Bounds.H
	} else {
		n += pad.Left + pad.Right
	}
	if a.Preferred > 0 {
		n = a.Preferred
	} else if a.Mode == "fixed" || (a.Mode == "" && fixed > 0) {
		n = fixed
	}
	if a.Mode == "fill" && a.Preferred == 0 {
		n = a.Min
	}
	if y && l.Aspect > 0 {
		n = b.Bounds.W / l.Aspect
	}
	if y {
		b.intrinsic.Y = constrain(a, n)
	} else {
		b.intrinsic.X = constrain(a, n)
	}
}

func resolved(a Axis, measured, span float32, stretch bool) float32 {
	if a.Mode == "percent" {
		return constrain(a, span*a.Percent)
	}
	if a.Mode == "fill" || stretch && a.Mode == "" {
		return constrain(a, span)
	}
	return measured
}

func (b *Box) set(y bool, start, size float32) {
	if y {
		b.Bounds.Y, b.Bounds.H = start, size
	} else {
		b.Bounds.X, b.Bounds.W = start, size
	}
}

func (p *layoutPass) free(i int, r mathx.Rect, y bool) {
	e := &p.Items[i].Element
	l := &e.Layout
	a, n, before, after := p.axis(i, y)
	start, span, offset := r.X, r.W, e.Bounds.X
	lo, hi, pivot, left, right := l.AnchorMin.X, l.AnchorMax.X, l.Pivot.X, l.Offset.Left, l.Offset.Right
	if y {
		start, span, offset = r.Y, r.H, e.Bounds.Y
		lo, hi, pivot, left, right = l.AnchorMin.Y, l.AnchorMax.Y, l.Pivot.Y, l.Offset.Top, l.Offset.Bottom
	}
	start += before
	span = max(0, span-before-after)
	size := resolved(a, n, span, e.Bounds == (mathx.Rect{}) && !l.Anchored)
	if hi > lo {
		size = constrain(a, (hi-lo)*span+right-left)
	}
	p.boxes[i].set(y, start+lo*span+offset+left-pivot*(size-span*(hi-lo)), size)
}

func aligned(start, extra float32, align string) float32 {
	switch align {
	case "center":
		return start + extra*.5
	case "end":
		return start + extra
	}
	return start
}

func (p *layoutPass) cross(j int, y bool, start, span float32, align string) {
	a, n, before, after := p.axis(j, y)
	available := max(0, span-before-after)
	n = resolved(a, n, available, align == "stretch")
	p.boxes[j].set(y, aligned(start+before, available-n, align), n)
}

func (p *layoutPass) mirror(i int) {
	b := &p.boxes[i]
	if b.flow != "row" && b.flow != "grid" && b.flow != "column" {
		return
	}
	r := p.Items[i].Element.Layout.Padding.inset(b.Bounds)
	for j := b.first; j >= 0; j = p.boxes[j].next {
		q := &p.boxes[j]
		q.Mirrored = true
		q.Bounds.X = 2*r.X + r.W - q.Bounds.X - q.Bounds.W
	}
}

func (p *layoutPass) distribute(i int, y bool) {
	b := &p.boxes[i]
	l := &p.Items[i].Element.Layout
	r := l.Padding.inset(b.Bounds)
	switch b.flow {
	case "row", "grid":
		if y {
			pos := r.Y
			for j := b.first; j >= 0; {
				first := j
				h := p.boxes[first].lineH
				if b.flow == "row" && l.Overflow != "wrap" {
					h = r.H
				}
				for j >= 0 && p.boxes[j].line == first {
					p.cross(j, true, pos, h, l.Align)
					j = p.boxes[j].next
				}
				pos += h + l.Gap
			}
			return
		}
		if b.flow == "grid" {
			cols := max(1, l.Columns)
			if l.MinColumn > 0 {
				cols = int(max(1, min(float32(MaxElements), (r.W+l.Gap)/(l.MinColumn+l.Gap))))
			}
			width := max(0, (r.W-l.Gap*float32(cols-1))/float32(cols))
			start, c := b.first, 0
			for j := b.first; j >= 0; j = p.boxes[j].next {
				if c == cols {
					c = 0
					start = j
				}
				p.boxes[j].line = start
				p.cross(j, false, r.X+float32(c)*(width+l.Gap), width, l.Align)
				c++
			}
			return
		}
		start := b.first
		used := float32(0)
		for j := b.first; j >= 0; j = p.boxes[j].next {
			a, n, pre, post := p.axis(j, false)
			if a.Mode == "percent" {
				n = constrain(a, a.Percent*r.W)
			}
			width := pre + n + post
			if start != j && l.Overflow == "wrap" && used+l.Gap+width > r.W {
				p.flex(start, j, false, r.X, r.W, l)
				start, used = j, 0
			}
			if j != start {
				used += l.Gap
			}
			used += width
			p.boxes[j].line = start
		}
		p.flex(start, -1, false, r.X, r.W, l)
	case "column":
		if y {
			p.flex(b.first, -1, true, r.Y, r.H, l)
			return
		}
		for j := b.first; j >= 0; j = p.boxes[j].next {
			p.cross(j, false, r.X, r.W, l.Align)
		}
	case "overlay":
		for j := b.first; j >= 0; j = p.boxes[j].next {
			if y {
				p.cross(j, true, r.Y, r.H, l.Align)
			} else {
				p.cross(j, false, r.X, r.W, l.Justify)
			}
		}
	default:
		for j := b.first; j >= 0; j = p.boxes[j].next {
			base := r
			if l.FullBleed && !p.Items[j].Element.Layout.FullBleed {
				base = intersect(base, p.Safe)
			}
			p.free(j, base, y)
		}
	}
}

func flexWeight(a Axis, grow, shrink bool) float32 {
	if grow {
		if a.Weight > 0 {
			return a.Weight
		}
		if a.Mode == "fill" {
			return 1
		}
	} else {
		if a.Shrink > 0 {
			return a.Shrink
		}
		if shrink {
			return 1
		}
	}
	return 0
}

// The residual is monotone in the common unit of flex. Bisection bounds work even for adversarial caps.
func (p *layoutPass) flex(first, stop int, y bool, start, span float32, l *Layout) {
	remaining := span
	for j := first; j != stop; j = p.boxes[j].next {
		a, n, pre, post := p.axis(j, y)
		if a.Mode == "percent" {
			n = constrain(a, span*a.Percent)
		}
		remaining -= pre + n + post
		if j != first {
			remaining -= l.Gap
		}
		p.boxes[j].set(y, 0, n)
	}
	grow := remaining > 0
	shrink := l.Overflow == "shrink"
	delta := func(j int, f float64) float32 {
		a, n, _, _ := p.axis(j, y)
		if a.Mode == "percent" {
			n = constrain(a, span*a.Percent)
		}
		return constrain(a, n+float32(f*float64(flexWeight(a, grow, shrink)))) - n
	}
	lo, hi := float64(0), float64(0)
	for j := first; j != stop; j = p.boxes[j].next {
		a, _, _, _ := p.axis(j, y)
		if w := flexWeight(a, grow, shrink); w > 0 {
			hi = max(hi, math.Abs(float64(remaining))/float64(w))
		}
	}
	if !grow {
		lo, hi = -hi, 0
	}
	for k := 0; k < 48 && hi > lo; k++ {
		mid := (lo + hi) * .5
		residual := float64(remaining)
		for j := first; j != stop; j = p.boxes[j].next {
			residual -= float64(delta(j, mid))
		}
		if math.Abs(residual) < 0.00001 {
			lo, hi = mid, mid
			break
		}
		if residual > 0 {
			lo = mid
		} else {
			hi = mid
		}
	}
	for j := first; j != stop; j = p.boxes[j].next {
		d := delta(j, (lo+hi)*.5)
		remaining -= d
		r := &p.boxes[j].Bounds
		if y {
			r.H += d
		} else {
			r.W += d
		}
	}
	start = aligned(start, max(0, remaining), l.Justify)
	for j := first; j != stop; j = p.boxes[j].next {
		_, _, before, after := p.axis(j, y)
		r := &p.boxes[j].Bounds
		if y {
			r.Y = start + before
			start = r.Y + r.H
		} else {
			r.X = start + before
			start = r.X + r.W
		}
		start += after + l.Gap
	}
}

// PlacePopup relocates the subtree as one overlay and recomputes clips from the new bounds.
func (t *Template) PlacePopup(boxes []Box, index int, safe, anchor mathx.Rect, gap float32) {
	if len(t.Items) != len(boxes) || uint(index) >= uint(len(boxes)) {
		return
	}
	old := boxes[index].Bounds
	dst := PopupBounds(safe, anchor, mathx.Vec2{X: old.W, Y: old.H}, gap)
	boxes[index].Bounds, boxes[index].Clip = dst, dst
	for i := index + 1; i < len(boxes) && t.Items[i].Parent >= index; i++ {
		b := &boxes[i]
		b.Bounds.X += dst.X - old.X
		b.Bounds.Y += dst.Y - old.Y
		b.Clip = intersect(boxes[t.Items[i].Parent].Clip, b.Bounds)
	}
}

func (p *layoutPass) finish() {
	for i := range p.boxes {
		b := &p.boxes[i]
		if !b.Visible {
			continue
		}
		l := &p.Items[i].Element.Layout
		b.Extent = mathx.Vec2{X: b.Bounds.W, Y: b.Bounds.H}
		for j := b.first; j >= 0; j = p.boxes[j].next {
			child := p.boxes[j].Bounds
			b.Extent.X = max(b.Extent.X, child.X+child.W-b.Bounds.X+l.Padding.Right)
			b.Extent.Y = max(b.Extent.Y, child.Y+child.H-b.Bounds.Y+l.Padding.Bottom)
		}
		if p.Scroll != nil && (b.flow == "scroll" || l.Overflow == "scroll") {
			off := p.Scroll(i)
			b.Scroll.X = max(0, min(off.X, b.Extent.X-b.Bounds.W))
			b.Scroll.Y = max(0, min(off.Y, b.Extent.Y-b.Bounds.H))
		}
	}
	for i := range p.boxes {
		b := &p.boxes[i]
		if !b.Visible {
			continue
		}
		if p.Items[i].Element.Control.Hidden || p.Items[i].Parent >= 0 && !p.boxes[p.Items[i].Parent].Visible {
			b.Visible = false
			b.Enabled = false
			continue
		}
		clip := p.Output
		if parent := p.Items[i].Parent; parent >= 0 {
			a := &p.boxes[parent]
			clip = a.Clip
			b.Bounds.X -= a.shift.X + a.Scroll.X
			b.Bounds.Y -= a.shift.Y + a.Scroll.Y
			b.shift = a.shift.Add(a.Scroll)
		}
		if !p.Items[i].Element.Layout.FullBleed {
			clip = intersect(clip, p.Safe)
		}
		if z := p.PixelScale; z > 0 {
			r := b.Bounds
			x, y := edge(r.X*z)/z, edge(r.Y*z)/z
			b.Bounds = mathx.Rect{X: x, Y: y, W: max(0, edge((r.X+r.W)*z)/z-x), H: max(0, edge((r.Y+r.H)*z)/z-y)}
		}
		b.Clip = intersect(clip, b.Bounds)
	}
}
