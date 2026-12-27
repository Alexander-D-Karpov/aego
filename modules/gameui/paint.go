package gameui

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/ui/draw"
)

var (
	track  = mathx.ColorRGB8(21, 36, 54)
	reject = mathx.ColorRGB8(250, 115, 97)
)

type paintList struct {
	*draw.List
	pixel float32
}

// Keep control edges visible when a screen is reduced to fit a player viewport or preview.
func (l paintList) outline(r mathx.Rect, color mathx.Color, width float32) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	l.RectOutline(r, color, min(r.W/2, r.H/2, max(l.pixel, width)))
}

func insetMark(r mathx.Rect, d float32) mathx.Rect {
	return mathx.Rect{X: r.X + d, Y: r.Y + d, W: r.W - 2*d, H: r.H - 2*d}
}

func (h *Host) drawRun(s *screen, r mathx.Rect, w *textRun, st uidoc.Style) {
	if w.run.Text == "" {
		return
	}
	if err := h.fonts.paint(h.list, r, w, st, s.scale); err != nil {
		s.err = err
	}
}

func (h *Host) paintControl(l paintList, s *screen, i int, r mathx.Rect, st uidoc.Style, state uidoc.State) {
	e := &s.template.Items[i].Element
	w := &s.state[i]
	c := &e.Control
	line := st.Indicator
	if state&uidoc.Disabled != 0 {
		line = mathx.Gray(.4)
	}
	switch e.Kind {
	case "checkbox", "toggle", "radio":
		mark := markWidth(e.Kind)
		gap := min(8, r.W*.15)
		m := min(18, r.H*.6, (r.W-2*gap)*18/mark)
		b := mathx.Rect{X: r.X + gap, Y: r.Center().Y - m/2, W: m * mark / 18, H: m}
		if w.run.RTL {
			b.X = r.X + r.W - b.W - gap
		}
		switch e.Kind {
		case "toggle":
			fill := track
			thumb := b
			thumb.W = m
			if w.checked {
				fill = line
			}
			if w.checked != w.run.RTL {
				thumb.X += b.W - m
			}
			l.Box(b, m*.5, fill, mathx.Color{})
			l.Box(insetMark(thumb, m*.12), m*.38, st.Ink, mathx.Color{})
		case "radio":
			l.Box(b, m*.5, st.Ink, mathx.Color{})
			l.Box(insetMark(b, min(m*.25, max(1, l.pixel))), m*.5, track, mathx.Color{})
			if w.checked {
				l.Box(insetMark(b, m*.29), m*.21, line, mathx.Color{})
			}
		default:
			l.outline(b, st.Ink, 1)
			if w.checked {
				x, y := b.X, b.Y
				width := max(2, l.pixel)
				l.Line(mathx.Vec2{X: x + m*.15, Y: y + m*.5}, mathx.Vec2{X: x + m*.42, Y: y + m*.76}, width, line)
				l.Line(mathx.Vec2{X: x + m*.42, Y: y + m*.76}, mathx.Vec2{X: x + m*.86, Y: y + m*.18}, width, line)
			}
		}
		if !w.run.RTL {
			r.X += mark + 14
		}
		r.W = labelWidth(e.Kind, r.W)
	case "slider", "progress":
		b := r
		if e.Kind == "slider" {
			if c.Vertical {
				b.W = min(6, r.W)
				b.X = r.Center().X - b.W/2
			} else {
				b.H = min(6, r.H)
				b.Y = r.Center().Y - b.H/2
			}
		}
		l.Rect(b, track)
		value := s.numeric(i).Fraction(w.value)
		fill := b
		if c.Vertical {
			fill.H *= value
			if c.Reverse {
				fill.Y += b.H - fill.H
			}
		} else {
			fill.W *= value
			if c.Reverse {
				fill.X += b.W - fill.W
			}
		}
		if fill.W > 0 && fill.H > 0 {
			l.Rect(fill, line)
		}
		if e.Kind == "slider" {
			if c.Reverse {
				value = 1 - value
			}
			thumb := r
			if c.Vertical {
				thumb.H = min(7, r.H)
				thumb.Y += (r.H - thumb.H) * value
			} else {
				thumb.W = min(7, r.W)
				thumb.X += (r.W - thumb.W) * value
			}
			l.Rect(thumb, st.Ink)
		}
	case "stepper":
		for j := 0; j < 2; j++ {
			cx, cy := r.X+12+float32(j)*(r.W-24), r.Center().Y
			l.Rect(mathx.Rect{X: cx - 4, Y: cy - 1, W: 9, H: 2}, st.Ink)
			if j == 1 {
				l.Rect(mathx.Rect{X: cx, Y: cy - 4, W: 2, H: 9}, st.Ink)
			}
		}
	case "textInput":
		if w.editing {
			h.paintEdit(s, i, r, st)
			return
		}
		if w.committed == "" {
			st.Ink.A *= .68
		}
	case "tabs", "list":
		h.paintOptions(l, s, i, st)
		return
	case "dropdown":
		x, y := r.X+r.W-12, r.Center().Y
		l.Line(mathx.Vec2{X: x - 4, Y: y - 2}, mathx.Vec2{X: x, Y: y + 2}, 1.5, st.Ink)
		l.Line(mathx.Vec2{X: x, Y: y + 2}, mathx.Vec2{X: x + 4, Y: y - 2}, 1.5, st.Ink)
		r.W = max(0, r.W-18)
	case "slot":
		if w.item == "" {
			l.outline(r, st.Ink, 1)
		}
	case "spacer":
		return
	}
	w.textRun.revealed = w.controlState.reveal
	w.highlight = nil
	if w.reading != nil && w.reading.text == w.run.Text {
		w.highlight = w.reading
	}
	h.drawRun(s, r, &w.textRun, st)
}

func (h *Host) paintOptions(l paintList, s *screen, i int, st uidoc.Style) {
	e := &s.template.Items[i].Element
	w := &s.state[i]
	box := s.optionsArea(i)
	l.PushClip(box)
	defer l.PopClip()
	w.first = min(w.first, max(0, len(w.options)-s.window(i)))
	n := min(len(w.options)-w.first, s.window(i))
	if e.Kind == "tabs" {
		n = len(w.options)
		w.first = 0
	}
	if cap(w.rows) < n {
		h.profile.RowsCreated += uint64(n)
		w.rows = make([]textRun, n)
	}
	w.rows = w.rows[:n]
	for j := range w.rows {
		k := w.first + j
		option := w.options[k]
		part := box
		if e.Kind == "tabs" {
			part.W /= float32(n)
			part.X += float32(j) * part.W
		} else {
			part.Y += float32(j) * e.Control.RowHeight
			part.H = e.Control.RowHeight
		}
		l.PushClip(part)
		if k == w.chosen {
			l.Rect(part, st.Fill.Lerp(st.Indicator, .28))
		}
		if k == w.cursor {
			l.outline(part, st.Focus, 1)
		}
		row := &w.rows[j]
		h.measureRun(s, i, part.W, row, option.Label)
		style := st
		if option.Disabled {
			style.Ink.A *= .5
		}
		h.drawRun(s, part, row, style)
		l.PopClip()
	}
	if n < len(w.options) {
		h.scrollBar(box, float32(n), float32(len(w.options)), float32(w.first), st.Indicator)
	}
}

func (h *Host) scrollBar(r mathx.Rect, size, total, start float32, color mathx.Color) {
	if total <= size || size <= 0 {
		return
	}
	height := min(r.H, max(8, r.H*size/total))
	h.list.Rect(mathx.Rect{X: r.X + r.W - 5, Y: r.Y + (r.H-height)*start/(total-size), W: 4, H: height}, color)
}

func (h *Host) paintOverlays(l paintList, key slot, s *screen) {
	l.PushClip(s.viewport.Safe)
	defer l.PopClip()
	for j := range h.inputs {
		p := &h.inputs[j]
		if t := p.dropdown; t.slot == key && t.index < len(s.state) && s.state[t.index].open {
			st := h.paintStyle(s, t.index, h.state(key, s, t.index))
			r := s.optionsArea(t.index)
			l.Rect(r, track)
			h.paintOptions(l, s, t.index, st)
			l.outline(r, st.Focus, 1)
			continue
		}
		if t := p.drag.source; t.slot == key {
			dst := p.hover
			if !p.pointerOwned {
				dst = p.focus
			}
			label := p.drag.item
			if dst.slot == key {
				reason := h.dropReason(j, dst, transfer{p.drag, s.state[dst.index].revision})
				color := h.paintStyle(s, dst.index, h.state(key, s, dst.index)).Indicator
				if reason != "" {
					color = reject
					label += " · " + reason
				}
				l.outline(s.boxes[dst.index].Clip, color, 2)
			} else {
				dst = t
			}
			h.bubble(l, s, t.index, s.boxes[dst.index].Clip, &h.dragRuns[j], label, 5)
		} else if t := p.tip; t.slot == key && t.index < len(s.state) && s.template.Items[t.index].Key == t.key && s.boxes[t.index].Visible {
			c := &s.template.Items[t.index].Element.Control
			if tip := s.state[t.index].tooltip; tip != "" && p.tipTime >= c.Delay {
				h.bubble(l, s, t.index, s.boxes[t.index].Clip, &h.tipRuns[j], tip, c.Gap)
			}
		}
	}
}

func (h *Host) bubble(l paintList, s *screen, i int, anchor mathx.Rect, tex *textRun, msg string, gap float32) {
	st := s.template.Items[i].Style(0, nil)
	size := h.measureRun(s, i, min(320, s.viewport.Safe.W), tex, msg)
	r := uidoc.PopupBounds(s.viewport.Safe, anchor, size.Add(mathx.Vec2{X: 20, Y: 14}), gap)
	l.PushClip(r)
	l.Rect(r, track)
	l.outline(r, st.Focus, 1)
	st.Ink = mathx.White
	h.drawRun(s, r, tex, st)
	l.PopClip()
}
