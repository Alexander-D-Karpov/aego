package gameui

import (
	"fmt"
	"slices"
	"strconv"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene"
)

type controlState struct {
	reading                          *reading
	reveal                           uint32
	value                            float32
	checked, open, inactive, editing bool
	revealSelection                  bool
	options                          []uidoc.Choice
	chosen, cursor, first            int
	revision                         uint64
	item, itemType, committed, hint  string
	edit                             *textEdit
	returnTo, lastFocus              target
}

func initControl(e *uidoc.Element) controlState {
	c := &e.Control
	w := controlState{value: c.Value, checked: c.Checked, open: c.Open, options: c.Options, item: c.Item, itemType: c.ItemType, committed: e.Text}
	w.choose(c.Key)
	return w
}

func (w *controlState) choose(key string) {
	w.chosen = -1
	for i, q := range w.options {
		if !q.Disabled {
			if w.chosen < 0 {
				w.chosen = i
			}
			if q.Key == key {
				w.chosen = i
				break
			}
		}
	}
	w.cursor = w.chosen
}
func (w *controlState) selected() uidoc.Choice {
	if w.chosen >= 0 && w.chosen < len(w.options) {
		return w.options[w.chosen]
	}
	return uidoc.Choice{}
}

func (s *screen) locate(i int, id uidoc.ElementID) int {
	if id.IsZero() {
		return -1
	}
	j, ok := s.byID[ids.DeriveNodeID(s.template.Items[i].Namespace, id)]
	if !ok {
		return -1
	}
	return j
}

func (s *screen) collapsed(i int) bool {
	w := &s.state[i]
	if w.inactive || w.bound != nil && w.bound.collapsed {
		return true
	}
	switch s.template.Items[i].Element.Kind {
	case "dialog", "popup", "notice":
		return !w.open
	}
	return false
}
func (s *screen) checkRadio(i int) {
	for j := range s.state {
		other := &s.template.Items[j]
		if other.Namespace == s.template.Items[i].Namespace && other.Element.Kind == "radio" && other.Element.Control.Group == s.template.Items[i].Element.Control.Group {
			s.state[j].checked = j == i
		}
	}
}

func (s *screen) syncTabs(i int) {
	w := &s.state[i]
	for j, q := range w.options {
		if k := s.locate(i, q.Panel); k >= 0 {
			s.state[k].inactive = j != w.chosen
		}
	}
	s.layoutDirty = true
}

func (s *screen) text(i int) string {
	e := &s.template.Items[i].Element
	w := &s.state[i]
	switch e.Kind {
	case "textInput":
		if w.editing {
			return w.draft
		}
		if w.committed == "" {
			return w.placeholder
		}
		return w.committed
	case "dropdown":
		return w.selected().Label
	case "list", "tabs":
		return ""
	case "stepper":
		return strconv.FormatFloat(float64(w.value), 'f', -1, 32)
	case "slot":
		if w.item != "" {
			return w.item
		}
	case "hint":
		if w.hint != "" {
			return w.hint
		}
	}
	if w.bound != nil && w.bound.hasText {
		return w.bound.text
	}
	return e.Text
}

func (s *screen) descendant(i, root int) bool {
	for j := i; j >= 0; j = s.template.Items[j].Parent {
		if j == root {
			return true
		}
	}
	return false
}

func (s *screen) modal() int {
	if len(s.modals) == 0 {
		return -1
	}
	return s.modals[len(s.modals)-1]
}

func (s *screen) scoped(i int) bool {
	return s.modal() < 0 || s.descendant(i, s.modal())
}

func (h *Host) ModalOpen() bool {
	for _, key := range h.order {
		if s, ok := h.arena.Get(key); ok && s.scale > 0 && s.modal() >= 0 {
			return true
		}
	}
	return false
}

func (h *Host) modal(player int) target {
	var local target
	for i := len(h.order) - 1; i >= 0; i-- {
		key := h.order[i]
		s, _ := h.arena.Get(key)
		if s.scale <= 0 || s.modal() < 0 {
			continue
		}
		if s.root.Player < 0 {
			return s.at(key, s.modal())
		}
		if int(s.root.Player) == player && local.slot.IsZero() {
			local = s.at(key, s.modal())
		}
	}
	return local
}

func (h *Host) show(from target, player int, id uidoc.ElementID) bool {
	s, ok := h.resolve(from)
	if !ok {
		return false
	}
	i := s.locate(from.index, id)
	if i < 0 || s.state[i].open && !s.state[i].closing {
		return false
	}
	w := &s.state[i]
	e := &s.template.Items[i].Element
	if h.session != nil && s.root.Player < 0 && e.Kind == "dialog" && h.session.SessionOwner() != player {
		return false
	}
	if w.closing {
		if i != s.modal() {
			return false
		}
		h.transition(s, i, player, true)
		return true
	}
	w.open = true
	s.layoutDirty = true
	if e.Kind == "notice" {
		w.lifetime = max(1, e.Control.Delay)
		h.announce(s.text(i), player, "notice")
		return true
	}
	w.returnTo = from
	s.modals = append(s.modals, i)
	h.layout(h.surface.Width, h.surface.Height)
	if !s.boxes[i].Visible || s.boxes[i].Clip.W <= 0 || s.boxes[i].Clip.H <= 0 {
		w.open = false
		s.modals = s.modals[:len(s.modals)-1]
		s.layoutDirty = true
		return false
	}
	if !h.lockModal(w, e.Control.Pause) {
		w.open = false
		s.modals = s.modals[:len(s.modals)-1]
		s.layoutDirty = true
		return false
	}
	h.transition(s, i, player, true)
	h.notify(s.at(from.slot, i), player, Opened)
	h.dirty = true
	h.sortScreens()
	p := &h.inputs[player]
	p.focus = h.next(player, target{}, 1)
	return true
}

func (h *Host) dismiss(player int) bool {
	t := h.modal(player)
	s, ok := h.resolve(t)
	if !ok {
		return false
	}
	w := &s.state[t.index]
	if w.closing {
		return true
	}
	if h.transition(s, t.index, player, false) {
		return true
	}
	h.finishDismiss(t, player)
	h.sortScreens()
	return true
}

func (h *Host) finishDismiss(t target, player int) {
	s, ok := h.resolve(t)
	if !ok || s.modal() != t.index {
		return
	}
	w := &s.state[t.index]
	h.unlockModal(w)
	w.open = false
	if s.draft != nil && !s.draft.Done() && s.draftOwner == t.key {
		s.draft.Revert()
		h.flushModel(s)
	}
	s.modals = s.modals[:len(s.modals)-1]
	if h.preferences != nil && h.preferences.dialog == t {
		h.releasePreferences()
	}
	h.dirty = true
	s.layoutDirty = true
	h.layout(h.surface.Width, h.surface.Height)
	for i := range h.inputs {
		p := &h.inputs[i]
		if i != player && p.focus.slot != t.slot {
			continue
		}
		p.focus = w.returnTo
		if !h.usable(i, p.focus, true) {
			p.focus = h.next(i, target{}, 1)
		}
	}
	w.returnTo = target{}
	w.closing = false
	h.notify(t, player, Closed)
}

func (s *screen) optionsArea(i int) mathx.Rect {
	box := s.boxes[i].Bounds
	if s.template.Items[i].Element.Kind == "dropdown" {
		size := mathx.Vec2{X: box.W, Y: min(8, float32(len(s.state[i].options))) * s.template.Items[i].Element.Control.RowHeight}
		box = uidoc.PopupBounds(s.viewport.Safe, box, size, 3)
	}
	return box
}

func (s *screen) window(i int) int {
	return max(1, min(256, int(s.optionsArea(i).H/s.template.Items[i].Element.Control.RowHeight)))
}

func (s *screen) revealChoice(i int) {
	w := &s.state[i]
	// Scripts can populate a reopened list before its first layout.
	w.revealSelection = s.scale <= 0 || i >= len(s.boxes)
	if w.revealSelection {
		return
	}
	n := s.window(i)
	w.first = max(0, min(len(w.options)-n, min(w.cursor, max(w.first, w.cursor+1-n))))
	w.scroll.Y = float32(w.first) * s.template.Items[i].Element.Control.RowHeight
}

func (s *screen) optionAt(i int, at mathx.Vec2) int {
	b := s.optionsArea(i)
	if !b.Contains(at) || b.W <= 0 {
		return -1
	}
	w := &s.state[i]
	e := &s.template.Items[i].Element
	row := int((at.Y-b.Y)/e.Control.RowHeight) + w.first
	if e.Kind == "tabs" {
		row = int((at.X - b.X) * float32(len(w.options)) / b.W)
	}
	if row < 0 || row >= len(w.options) || w.options[row].Disabled {
		return -1
	}
	return row
}

// ReplaceChoices rebinds a list by stable option key in one step.
func (h *Host) ReplaceChoices(root scene.NodeHandle, key uidoc.ElementID, options []uidoc.Choice) error {
	k := h.roots[root]
	s, ok := h.arena.Get(k)
	if !ok {
		return fmt.Errorf("screen closed")
	}
	i, ok := s.byID[key]
	if !ok {
		return fmt.Errorf("missing placement %s", key)
	}
	kind := s.template.Items[i].Element.Kind
	if kind != "list" && kind != "dropdown" {
		return fmt.Errorf("expected list or dropdown")
	}
	if err := uidoc.CheckChoices(options); err != nil {
		return err
	}
	w := &s.state[i]
	old := w.selected().Key
	w.options = slices.Clone(options)
	w.revision++
	w.choose(old)
	s.revealChoice(i)
	s.layoutDirty = true
	for j := range h.inputs {
		p := &h.inputs[j]
		if p.capture == s.at(k, i) {
			p.capture = target{}
		}
		if p.drag.source.slot == k {
			p.drag = drag{}
		}
	}
	return nil
}

func (h *Host) selectOption(t target, player, index int) bool {
	s, ok := h.resolve(t)
	if !ok {
		return false
	}
	w := &s.state[t.index]
	if index < 0 || index >= len(w.options) || w.options[index].Disabled {
		return false
	}
	changed := w.chosen != index
	w.chosen, w.cursor = index, index
	s.revealChoice(t.index)
	e := &s.template.Items[t.index].Element
	if e.Kind == "tabs" {
		s.syncTabs(t.index)
	}
	if e.Kind == "dropdown" {
		w.open = false
		h.inputs[player].dropdown = target{}
	}
	s.layoutDirty = true
	if changed || e.Kind == "list" {
		h.notify(t, player, Select)
		h.activate(t, player)
	}
	return true
}
func (h *Host) adjust(t target, player int, v float32, commit bool) {
	s, ok := h.resolve(t)
	if !ok {
		return
	}
	w := &s.state[t.index]
	n := s.numeric(t.index).Snap(v)
	if n == w.value {
		return
	}
	w.value = n
	h.notify(t, player, Change)
	s.layoutDirty = s.layoutDirty || s.template.Items[t.index].Element.Kind == "stepper"
	if commit {
		h.activate(t, player)
	}
}

func (h *Host) submit(player int, t target, at *mathx.Vec2) {
	s, ok := h.resolve(t)
	if !ok || !h.usable(player, t, true) {
		return
	}
	i := t.index
	w := &s.state[i]
	e := &s.template.Items[i].Element
	c := &e.Control
	if s.root.Player < 0 && h.session != nil {
		if h.lastSubmit == t {
			return
		}
		h.lastSubmit = t
	}
	if !h.notify(t, player, Activate) || !h.usable(player, t, true) {
		return
	}
	p := &h.inputs[player]
	switch e.Kind {
	case "checkbox", "toggle":
		w.checked = !w.checked
	case "radio":
		if w.checked {
			return
		}
		s.checkRadio(i)
	case "textInput":
		h.editInput(t, player, w.editing)
		return
	case "slider":
		return
	case "stepper":
		step := c.Step
		if at != nil && at.X < s.boxes[i].Bounds.Center().X {
			step = -step
		}
		h.adjust(t, player, w.value+step, true)
		return
	case "dropdown":
		if !w.open {
			w.open = true
			w.cursor = w.chosen
			p.dropdown = t
			s.revealChoice(i)
			return
		}
		fallthrough
	case "list", "tabs":
		index := w.cursor
		if at != nil {
			index = s.optionAt(i, *at)
		}
		h.selectOption(t, player, index)
		return
	case "slot":
		h.pickOrDrop(t, player)
		return
	}
	if c.Settings != "" && h.scene != nil {
		if err := h.ApplySettings(s.reference(i), c.Settings == "apply"); err != nil {
			ev := s.event(i, player, Rejected)
			ev.Reason = err.Error()
			h.emit(t, ev)
			return
		}
		h.flushModel(s)
	}
	if !c.Target.IsZero() {
		h.show(t, player, c.Target)
	}
	if c.Close {
		h.dismiss(player)
	}
	h.activate(t, player)
}
