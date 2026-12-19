package uidoc

import "aego/core/mathx"

type Box struct {
	Bounds, Clip     mathx.Rect
	Visible, Enabled bool
}

func intersect(a, b mathx.Rect) mathx.Rect {
	x, y := max(a.X, b.X), max(a.Y, b.Y)
	return mathx.Rect{X: x, Y: y, W: max(0, min(a.X+a.W, b.X+b.W)-x), H: max(0, min(a.Y+a.H, b.Y+b.H)-y)}
}

// Arrange works in output pixels for the author canvas or logical units for a screen view.
func (t *Template) Arrange(dst []Box, area mathx.Rect, scale float32) []Box {
	if scale <= 0 || area.W <= 0 || area.H <= 0 {
		return dst[:0]
	}
	if cap(dst) < len(t.Items) {
		dst = make([]Box, len(t.Items))
	}
	dst = dst[:len(t.Items)]
	size := t.Root.Size.Scale(scale)
	canvas := mathx.Rect{X: area.X + (area.W-size.X)/2, Y: area.Y + (area.H-size.Y)/2, W: size.X, H: size.Y}
	for i, p := range t.Items {
		w := &dst[i]
		e := &p.Element
		w.Visible, w.Enabled = e.Visible, e.Enabled
		base, clip := canvas, area
		if p.Parent >= 0 {
			parent := &dst[p.Parent]
			base, clip = parent.Bounds, parent.Clip
			w.Visible = w.Visible && parent.Visible
			w.Enabled = w.Enabled && parent.Enabled
		}
		r := e.Bounds
		if r == (mathx.Rect{}) {
			w.Bounds = base
		} else {
			w.Bounds = mathx.Rect{X: base.X + scale*r.X, Y: base.Y + scale*r.Y, W: scale * r.W, H: scale * r.H}
		}
		w.Clip = intersect(clip, w.Bounds)
	}
	return dst
}
