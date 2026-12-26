package gameui

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/platform"
	raw "go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text/shaped"
)

type textEdit struct {
	cursor, anchor int
	invalid        bool
	visual         int
	pre            raw.Composition
	preRunes       int
	preview        string
	click          float32
	last           mathx.Vec2
	undo, redo     []editPoint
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
	if string(next) != w.draft {
		w.edit.undo = pushPoint(w.edit.undo, w)
		w.edit.redo = nil
	}
	w.edit.visual = -1
	w.draft = string(next)
	end, _ := slices.BinarySearch(boundaries, lo+len(part))
	w.edit.cursor, w.edit.anchor, w.edit.invalid = boundaries[end], boundaries[end], false
	s.layoutDirty = true
}

type editPoint struct {
	text           string
	cursor, anchor int
}

func (e textEdit) clone() (*textEdit, int) {
	n := len(e.preview) + len(e.pre.Text)
	e.undo = slices.Clone(e.undo)
	e.redo = slices.Clone(e.redo)
	for _, points := range [][]editPoint{e.undo, e.redo} {
		for _, p := range points {
			n += len(p.text) + 32
		}
	}
	return &e, n
}

func pushPoint(points []editPoint, w *widget) []editPoint {
	points = append(points, editPoint{w.draft, w.edit.cursor, w.edit.anchor})
	used := 0
	for i := len(points) - 1; i >= 0; i-- {
		used += len(points[i].text)
		if used > 256<<10 || len(points)-i > 64 {
			clear(points[:i+1])
			return points[i+1:]
		}
	}
	return points
}

func undoEdit(w *widget, redo bool) bool {
	e := w.edit
	from, to := &e.undo, &e.redo
	if redo {
		from, to = to, from
	}
	if len(*from) == 0 {
		return false
	}
	*to = pushPoint(*to, w)
	i := len(*from) - 1
	p := (*from)[i]
	(*from)[i] = editPoint{}
	*from = (*from)[:i]
	w.draft, e.cursor, e.anchor, e.visual, e.invalid = p.text, p.cursor, p.anchor, -1, false
	return true
}

func (h *Host) typeText(player int, in *raw.State, claims inputactions.Claims, changed bool) bool {
	t := h.inputs[player].focus
	s, ok := h.resolve(t)
	if !ok {
		return false
	}
	w := &s.state[t.index]
	if !w.editing {
		return false
	}
	claims.BlockGameplay()
	if _, _, cancelled := in.Pointer(); cancelled {
		h.stopEdit(t, false)
		return true
	}
	edit := w.edit
	edit.click = max(0, edit.click-max(0, h.surface.Seconds))
	pre := in.Editing()
	composing := edit.pre.Text != "" || pre.Updated
	if changed && h.textOwner != nil && h.textOwner != edit {
		return true
	}
	typed := false
	in.ForEachCommit(func(str string) {
		typed = true
		h.insertText(t, str)
	})
	if composing {
		if in.KeyPressed(raw.KeyEscape) || typed && !pre.Updated {
			pre = raw.Composition{Updated: true}
		}
		if pre.Updated {
			preeditText(w, pre)
			s.layoutDirty = true
		}
		return true
	}
	if typed {
		return true
	}
	mods := in.Mods()
	for _, key := range [...]raw.Scancode{raw.KeyA, raw.KeyZ, raw.KeyY, raw.KeyV, raw.KeyC, raw.KeyX} {
		if in.KeyPressed(key) {
			mods = in.KeyMods(key)
			break
		}
	}
	if mods&(raw.ModCtrl|raw.ModSuper) != 0 {
		switch {
		case in.KeyPressed(raw.KeyA):
			edit.anchor, edit.cursor = 0, utf8.RuneCountInString(w.draft)
		case in.KeyPressed(raw.KeyZ) || in.KeyPressed(raw.KeyY):
			if undoEdit(w, in.KeyPressed(raw.KeyY) || mods&raw.ModShift != 0) {
				s.layoutDirty = true
			}
		case in.KeyPressed(raw.KeyV) && h.clipboard != nil:
			if _, nativePaste := h.clipboard.(interface{ PasteAsTextEvent() }); !nativePaste {
				if str := h.clipboard.ClipboardText(); str != "" {
					h.insertText(t, str)
				}
			}
		case (in.KeyPressed(raw.KeyC) || in.KeyPressed(raw.KeyX)) && h.clipboard != nil:
			lo, hi := min(edit.cursor, edit.anchor), max(edit.cursor, edit.anchor)
			if lo != hi {
				h.clipboard.SetClipboardText(string([]rune(w.draft)[lo:hi]))
				if in.KeyPressed(raw.KeyX) {
					h.insertText(t, "")
				}
			}
		default:
			return false
		}
		return true
	}
	for _, key := range [...]raw.Scancode{raw.KeyLeft, raw.KeyRight, raw.KeyUp, raw.KeyDown, raw.KeyHome, raw.KeyEnd, raw.KeyBackspace, raw.KeyDelete} {
		if !in.KeyRepeated(key) {
			continue
		}
		if key == raw.KeyBackspace || key == raw.KeyDelete {
			if edit.anchor == edit.cursor {
				boundaries := shaped.Boundaries([]rune(w.draft), nil)
				index, _ := slices.BinarySearch(boundaries, edit.cursor)
				if key == raw.KeyBackspace {
					index = max(0, index-1)
				} else {
					index = min(len(boundaries)-1, index+1)
				}
				edit.anchor = boundaries[index]
			}
			h.insertText(t, "")
		} else {
			h.positions(w).move(edit, key)
			if in.KeyMods(key)&raw.ModShift == 0 {
				edit.anchor = edit.cursor
			}
		}
		return true
	}
	return false
}

func (h *Host) focusedEdit() (*screen, int) {
	for i := range h.inputs {
		t := h.inputs[i].focus
		if s, ok := h.resolve(t); ok && s.state[t.index].editing {
			return s, t.index
		}
	}
	return nil, 0
}

func (h *Host) TextInput() (bool, mathx.Rect, int) {
	s, i := h.focusedEdit()
	if s == nil {
		return false, mathx.Rect{}, 0
	}
	w := &s.state[i]
	_, r := h.geometry(w, editArea(s.boxes[i].Bounds), s.template.Items[i].Style(0, nil).FontSize*s.viewport.TextScale)
	a, b := s.viewport.ToInput(mathx.Vec2{X: r.X, Y: r.Y}), s.viewport.ToInput(mathx.Vec2{X: r.X + r.W, Y: r.Y + r.H})
	return true, mathx.Rect{X: a.X, Y: a.Y, W: max(1, b.X-a.X), H: max(1, b.Y-a.Y)}, 0
}

// SetTextClipboard connects an offscreen Game View to its owning window.
func (h *Host) SetTextClipboard(c platform.Clipboard) { h.clipboard = c }

func (h *Host) hitText(p mathx.Vec2) bool {
	t := h.hit(0, p)
	s, ok := h.resolve(t)
	return ok && s.template.Items[t.index].Element.Kind == "textInput" && s.boxes[t.index].Enabled
}
func (h *Host) syncTextInput(window platform.Window) {
	h.clipboard, _ = window.(platform.Clipboard)
	if w, ok := window.(interface{ SetTextInputHitTest(func(mathx.Vec2) bool) }); ok {
		if !h.hitInstalled {
			w.SetTextInputHitTest(h.hitText)
			h.hitInstalled = true
		}
	}
	want, area, cursor := h.TextInput()
	var owner *textEdit
	if s, i := h.focusedEdit(); s != nil {
		owner = s.state[i].edit
	}
	if !want || any(h.textDevice) != window || owner != h.textOwner {
		h.textOwner = owner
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
