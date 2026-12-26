package gameui

import (
	"slices"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/uidoc"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text/shaped"
)

type caretStop struct {
	pos     int
	x, y, h float32
}
type caretMap struct {
	cells []shaped.Cell
	stops []caretStop
}

func (h *Host) positions(w *widget) *caretMap {
	if w.carets != nil {
		return w.carets
	}
	c := &caretMap{}
	w.carets = c
	if w.layout != nil {
		c.cells = w.layout.Cells(w.run.Text, w.align)
	} else if f := h.fonts.metrics(); f != nil && w.run.Size > 0 {
		runes := []rune(w.bitmap)
		cuts := shaped.Boundaries(runes, nil)
		scale := w.run.Size / f.Size
		height := f.LineHeight * scale
		var x, y float32
		prev := rune(-1)
		for i, end := range cuts[1:] {
			at := cuts[i]
			if runes[at] == '\n' {
				if x == 0 {
					c.cells = append(c.cells, shaped.Cell{Left: at, Right: at, Y: y, Height: height})
				}
				y += height
				x, prev = 0, -1
				if end == len(runes) {
					c.cells = append(c.cells, shaped.Cell{Left: end, Right: end, Y: y, Height: height})
				}
				continue
			}
			start := x
			for _, r := range runes[at:end] {
				if prev != -1 {
					x += f.Kern(prev, r) * scale
				}
				x += f.Advance(r) * scale
				prev = r
			}
			c.cells = append(c.cells, shaped.Cell{Left: at, Right: end, X: start, End: x, Y: y, Height: height})
		}
	}
	add := func(pos int, x, y, h float32) {
		stop := caretStop{pos, x, y, h}
		if len(c.stops) == 0 || c.stops[len(c.stops)-1] != stop {
			c.stops = append(c.stops, stop)
		}
	}
	for _, cell := range c.cells {
		add(cell.Left, cell.X, cell.Y, cell.Height)
		add(cell.Right, cell.End, cell.Y, cell.Height)
	}
	if len(c.stops) == 0 {
		add(0, 0, 0, max(w.run.Size, 1))
	}
	return c
}

func (c *caretMap) find(pos, hint int) int {
	if uint(hint) < uint(len(c.stops)) && c.stops[hint].pos == pos {
		return hint
	}
	for i, x := range c.stops {
		if x.pos == pos {
			return i
		}
	}
	return len(c.stops) - 1
}
func (c *caretMap) hit(x, y float32) int {
	best := 0
	dy, dx := float32(1e30), float32(1e30)
	for i, t := range c.stops {
		a, b := max(0, t.y-y, y-(t.y+t.h)), mathx.Abs(x-t.x)
		if a < dy || a == dy && b < dx {
			dy, dx, best = a, b, i
		}
	}
	return best
}
func (c *caretMap) move(edit *textEdit, key raw.Scancode) {
	i := c.find(edit.cursor, edit.visual)
	t := c.stops[i]
	switch key {
	case raw.KeyRight:
		i = min(i+1, len(c.stops)-1)
	case raw.KeyLeft:
		i = max(0, i-1)
	case raw.KeyEnd:
		for i+1 < len(c.stops) && c.stops[i+1].y == t.y {
			i++
		}
	case raw.KeyHome:
		for i > 0 && c.stops[i-1].y == t.y {
			i--
		}
	case raw.KeyUp:
		if t.y > 0 {
			i = c.hit(t.x, t.y-.5)
		}
	case raw.KeyDown:
		if t.y < c.stops[len(c.stops)-1].y {
			i = c.hit(t.x, t.y+t.h+.5)
		}
	}
	edit.visual, edit.cursor = i, c.stops[i].pos
}

func editArea(r mathx.Rect) mathx.Rect {
	return mathx.Rect{X: r.X + 6, Y: r.Y + 2, W: max(0, r.W-12), H: max(0, r.H-4)}
}

func (h *Host) geometry(w *widget, area mathx.Rect, height float32) (box, b mathx.Rect) {
	c := h.positions(w)
	e := w.edit
	index := e.cursor
	if e.pre.Text != "" {
		index = min(e.cursor, e.anchor) + e.pre.Start
	}
	t := c.stops[c.find(index, e.visual)]
	b = mathx.Rect{X: t.x, Y: t.y, W: 1.5, H: max(t.h, height)}
	w.scroll.X = max(0, min(b.X, max(w.scroll.X, b.X+b.W-area.W)))
	w.scroll.Y = max(0, min(b.Y, max(w.scroll.Y, b.Y+b.H-area.H)))
	box = mathx.Rect{X: area.X - w.scroll.X, Y: area.Y - w.scroll.Y + max(0, (area.H-max(b.H, w.size.Y))/2), W: w.size.X, H: w.size.Y}
	b.X += box.X
	b.Y += box.Y
	return
}
func (h *Host) placeCaret(s *screen, i int, pos mathx.Vec2, press bool) {
	w := &s.state[i]
	e := w.edit
	if e == nil || e.pre.Text != "" {
		return
	}
	box, _ := h.geometry(w, editArea(s.boxes[i].Bounds), w.run.Size)
	c := h.positions(w)
	j := c.hit(pos.X-box.X, pos.Y-box.Y)
	e.visual, e.cursor = j, min(utf8.RuneCountInString(w.draft), c.stops[j].pos)
	if press {
		e.anchor = e.cursor
		if e.click > 0 && e.last.Sub(pos).LenSq() < 25 {
			e.click = 0
			at := e.cursor
			if c.stops[j].x > pos.X-box.X && at > 0 {
				at--
			}
			e.anchor, e.cursor = shaped.WordAt([]rune(w.draft), at)
		} else {
			e.last, e.click = pos, .35
		}
	}
}

func (h *Host) paintEdit(s *screen, i int, r mathx.Rect, st uidoc.Style) {
	w := &s.state[i]
	area := editArea(r)
	box, b := h.geometry(w, area, st.FontSize*s.viewport.TextScale)
	l := h.list
	l.PushClip(area)
	st.Inset = uidoc.Insets{}
	e := w.edit
	lo, hi := min(e.cursor, e.anchor), max(e.cursor, e.anchor)
	if lo != hi || e.pre.Text != "" {
		for _, cell := range w.carets.cells {
			first, last := min(cell.Left, cell.Right), max(cell.Left, cell.Right)
			span := mathx.Rect{X: box.X + cell.X, Y: box.Y + cell.Y, W: cell.End - cell.X, H: cell.Height}
			start, end := lo, hi
			if e.pre.Text != "" {
				start = lo + e.pre.Start
				end = start + e.pre.Length
				if first < lo+e.preRunes && last > lo {
					l.Rect(mathx.Rect{X: span.X, Y: span.Y + span.H - 2, W: span.W, H: 1.5}, st.Ink)
				}
			}
			if first < end && last > start {
				l.Rect(span, mathx.ColorRGBA8(59, 119, 187, 180))
			}
		}
	}
	h.drawRun(s, box, &w.textRun, st)
	l.Rect(b, st.Ink)
	l.PopClip()
	if e.invalid {
		l.Rect(mathx.Rect{X: r.X, Y: r.Y + r.H - 4, W: r.W, H: 3}, reject)
	}
}

func preeditText(w *widget, p raw.Composition) {
	e := w.edit
	e.pre, e.preRunes, e.preview = raw.Composition{}, 0, ""
	if p.Text == "" || len(w.draft)+len(p.Text) > 65536 {
		return
	}
	part := []rune(p.Text)
	e.preRunes = len(part)
	if p.Start < 0 {
		p.Start = len(part)
	}
	edges := shaped.Boundaries(part, nil)
	snap := func(index int) int {
		i, _ := slices.BinarySearch(edges, max(0, min(len(part), index)))
		return edges[i]
	}
	end := snap(min(len(part), p.Start) + min(len(part), max(0, p.Length)))
	p.Start = snap(p.Start)
	p.Length = end - p.Start
	e.pre = p
	lo, hi := min(e.cursor, e.anchor), max(e.cursor, e.anchor)
	e.preview = string(slices.Replace([]rune(w.draft), lo, hi, part...))
}
