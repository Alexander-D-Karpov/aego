package gameui

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"aego/contracts/inputactions"
	"aego/core/mathx"
	"aego/format/uidoc"
	"aego/platform"
	raw "aego/platform/input"
	"aego/render/text/shaped"
)

type textEdit struct {
	cursor, anchor int
	invalid        bool
}

func (h *Host) editInput(t target, player int, commit bool) {
	s, ok := h.resolve(t)
	if !ok {
		return
	}
	w := &s.state[t.index]
	if commit {
		if h.stopEdit(t, true) {
			h.activate(t, player)
		}
		return
	}
	w.draft, w.editing = w.committed, true
	end := utf8.RuneCountInString(w.draft)
	w.edit = &textEdit{cursor: end, anchor: end}
	s.layoutDirty = true
}
func validInput(text, validator string) bool {
	switch validator {
	case "required":
		return strings.TrimSpace(text) != ""
	case "integer":
		_, err := strconv.ParseInt(text, 10, 64)
		return err == nil
	}
	return true
}
func (h *Host) stopEdit(t target, commit bool) bool {
	s, ok := h.resolve(t)
	if !ok {
		return false
	}
	w := &s.state[t.index]
	if !w.editing {
		return false
	}
	if commit {
		c := &s.template.Items[t.index].Element.Control
		w.edit.invalid = !validInput(w.draft, c.Validator)
		if w.edit.invalid {
			return false
		}
		w.committed = w.draft
	}
	w.edit, w.editing, w.draft = nil, false, ""
	s.layoutDirty = true
	return true
}

func (h *Host) insertText(t target, insert string) {
	s, ok := h.resolve(t)
	if !ok {
		return
	}
	w := &s.state[t.index]
	if !w.editing || len(insert) > 256<<10 || !utf8.ValidString(insert) {
		return
	}
	c := &s.template.Items[t.index].Element.Control
	insert = strings.ReplaceAll(insert, "\r", "")
	if !c.Multiline {
		insert = strings.ReplaceAll(insert, "\n", "")
	}
	buf := []rune(w.draft)
	lo, hi := min(w.edit.cursor, w.edit.anchor), max(w.edit.cursor, w.edit.anchor)
	part := []rune(insert)
	next := slices.Replace(buf, lo, hi, part...)
	boundaries := shaped.Boundaries(next, nil)
	if len(boundaries)-1 > c.MaxLength {
		if len(part) == 0 {
			return
		}
		left := c.MaxLength + 1 - len(shaped.Boundaries([]rune(w.draft), nil)) + len(shaped.Boundaries([]rune(w.draft)[lo:hi], nil)) - 1
		if left <= 0 {
			return
		}
		cuts := shaped.Boundaries(part, nil)
		if left >= len(cuts)-1 {
			return
		}
		h.insertText(t, string(part[:cuts[left]]))
		return
	}
	if len(next) > 65536 || len(string(next)) > 65536 {
		return
	}
	w.draft = string(next)
	end, _ := slices.BinarySearch(boundaries, lo+len(part))
	w.edit.cursor, w.edit.anchor, w.edit.invalid = boundaries[end], boundaries[end], false
	s.layoutDirty = true
}

func (h *Host) typeText(player int, in *raw.State, claims inputactions.Claims) {
	t := h.inputs[player].focus
	s, ok := h.resolve(t)
	if !ok {
		return
	}
	w := &s.state[t.index]
	if !w.editing {
		return
	}
	claims.BlockGameplay()
	if _, _, cancelled := in.Pointer(); cancelled {
		h.stopEdit(t, false)
		return
	}
	if len(in.Text()) > 0 {
		h.insertText(t, string(in.Text()))
	}
	edit := w.edit
	if in.Mods()&(raw.ModCtrl|raw.ModSuper) != 0 {
		switch {
		case in.KeyPressed(raw.KeyA):
			edit.anchor, edit.cursor = 0, utf8.RuneCountInString(w.draft)
		case in.KeyPressed(raw.KeyV) && h.clipboard != nil:
			h.insertText(t, h.clipboard.ClipboardText())
		case (in.KeyPressed(raw.KeyC) || in.KeyPressed(raw.KeyX)) && h.clipboard != nil:
			lo, hi := min(edit.cursor, edit.anchor), max(edit.cursor, edit.anchor)
			if lo != hi {
				h.clipboard.SetClipboardText(string([]rune(w.draft)[lo:hi]))
				if in.KeyPressed(raw.KeyX) {
					h.insertText(t, "")
				}
			}
		}
		return
	}
	for _, key := range [...]raw.Scancode{raw.KeyLeft, raw.KeyRight, raw.KeyHome, raw.KeyEnd, raw.KeyBackspace, raw.KeyDelete} {
		if !in.KeyRepeated(key) {
			continue
		}
		boundaries := shaped.Boundaries([]rune(w.draft), nil)
		index, _ := slices.BinarySearch(boundaries, edit.cursor)
		switch key {
		case raw.KeyLeft, raw.KeyBackspace:
			index = max(0, index-1)
		case raw.KeyRight, raw.KeyDelete:
			index = min(len(boundaries)-1, index+1)
		case raw.KeyHome:
			index = 0
		case raw.KeyEnd:
			index = len(boundaries) - 1
		}
		if key == raw.KeyBackspace || key == raw.KeyDelete {
			if edit.anchor == edit.cursor {
				edit.anchor = boundaries[index]
			}
			h.insertText(t, "")
		} else {
			edit.cursor = boundaries[index]
			if in.Mods()&raw.ModShift == 0 {
				edit.anchor = edit.cursor
			}
		}
	}
}

func (h *Host) TextInput() (bool, mathx.Rect, int) {
	for i := range h.inputs {
		t := h.inputs[i].focus
		if s, ok := h.resolve(t); ok && s.state[t.index].editing {
			r := s.boxes[t.index].Clip
			a, b := s.viewport.ToInput(mathx.Vec2{X: r.X, Y: r.Y}), s.viewport.ToInput(mathx.Vec2{X: r.X + r.W, Y: r.Y + r.H})
			return true, mathx.Rect{X: a.X, Y: a.Y, W: b.X - a.X, H: b.Y - a.Y}, s.state[t.index].edit.cursor
		}
	}
	return false, mathx.Rect{}, 0
}

func (h *Host) syncTextInput(window platform.Window) {
	h.clipboard, _ = window.(platform.Clipboard)
	want, area, cursor := h.TextInput()
	if !want || any(h.textDevice) != window {
		if h.textDevice != nil {
			h.textDevice.StopTextInput()
			h.textDevice = nil
		}
	}
	if !want {
		return
	}
	if h.textDevice == nil {
		t, ok := window.(platform.TextInputer)
		if !ok {
			return
		}
		h.textDevice = t
		t.StartTextInput()
	}
	h.textDevice.SetTextInputArea(area, cursor)
}

func (h *Host) caret(w *widget, index int) mathx.Rect {
	r := mathx.Rect{W: 1.5, H: max(1, w.run.Size)}
	if w.layout != nil {
		for _, line := range w.layout.Lines {
			r.H = line.Height
			start := (w.size.X - line.Width) * .5
			for _, g := range w.layout.Glyphs[line.First : line.First+line.Count] {
				if index >= g.Start && index <= g.End {
					f := float32(index-g.Start) / float32(max(1, g.End-g.Start))
					if w.run.RTL {
						f = 1 - f
					}
					r.X = start + g.X + f*g.Advance
					return r
				}
			}
			r.Y += line.Height
		}
		return r
	}
	if f := h.fonts.baked; f != nil {
		scale := w.run.Size / f.Size
		r.H = f.LineHeight * scale
		prev := rune(-1)
		for _, c := range w.draft {
			if index <= 0 {
				break
			}
			if c == '\n' {
				r.Y += r.H
				r.X = 0
				prev = -1
			} else {
				if prev != -1 {
					r.X += f.Kern(prev, c) * scale
				}
				r.X += f.Advance(c) * scale
				prev = c
			}
			index--
		}
	}
	return r
}

func (h *Host) paintEdit(s *screen, i int, r mathx.Rect, st uidoc.Style) {
	w := &s.state[i]
	a := h.caret(w, w.edit.anchor)
	b := h.caret(w, w.edit.cursor)
	if w.draft == "" {
		b.H = max(b.H, st.FontSize*s.viewport.TextScale)
	}
	area := mathx.Rect{X: r.X + 6, Y: r.Y + 2, W: max(0, r.W-12), H: max(0, r.H-4)}
	w.scroll.X = max(0, min(b.X, max(w.scroll.X, b.X+b.W-area.W)))
	w.scroll.Y = max(0, min(b.Y, max(w.scroll.Y, b.Y+b.H-area.H)))
	box := mathx.Rect{X: area.X - w.scroll.X, Y: area.Y - w.scroll.Y + max(0, (area.H-max(b.H, w.size.Y))/2), W: w.size.X, H: w.size.Y}
	l := h.list
	l.PushClip(area)
	st.Inset = uidoc.Insets{}
	if w.edit.anchor != w.edit.cursor {
		if a.Y > b.Y {
			a, b = b, a
		}
		for y := a.Y; y <= b.Y; y += max(1, a.H) {
			x, end := float32(0), w.size.X
			if y == a.Y {
				x = a.X
			}
			if y+a.H > b.Y {
				end = b.X
			}
			l.Rect(mathx.Rect{X: box.X + min(x, end), Y: box.Y + y, W: mathx.Abs(end - x), H: a.H}, mathx.ColorRGBA8(59, 119, 187, 180))
		}
		b = h.caret(w, w.edit.cursor)
	}
	h.drawRun(s, box, &w.textRun, st)
	b.X += box.X
	b.Y += box.Y
	l.Rect(b, st.Ink)
	l.PopClip()
	if w.edit.invalid {
		l.Rect(mathx.Rect{X: r.X, Y: r.Y + r.H - 4, W: r.W, H: 3}, reject)
	}
}
