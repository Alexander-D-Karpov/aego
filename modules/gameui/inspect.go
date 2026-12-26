package gameui

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene"
)

// ElementInfo is a detached inspection of one mounted placement in logical viewport units.
type ElementInfo struct {
	Issue                                                          string
	Document                                                       ids.AssetID
	Element, Placement, Parent                                     uidoc.ElementID
	Name, Role, Text, Action, ScriptEvent, Selection, Item         string
	Owner                                                          int
	Enabled, Visible, Interactive, Checked, Open, Editing, Invalid bool
	Value                                                          float32
	Bounds, Clip                                                   mathx.Rect
	Style                                                          uidoc.Style
	Focus, Capture                                                 [4]bool
	FirstRow, VisibleRows                                          int
}

func (h *Host) Elements(node scene.NodeHandle) []ElementInfo {
	key := h.roots[node]
	s, ok := h.arena.Get(key)
	if !ok || s.scale <= 0 {
		return nil
	}
	out := make([]ElementInfo, len(s.state))
	for i := range s.state {
		out[i] = h.element(key, s, i)
	}
	return out
}
func (h *Host) element(key slot, s *screen, i int) ElementInfo {
	var item ElementInfo
	p := &s.template.Items[i]
	e := &p.Element
	b := &s.boxes[i]
	w := &s.state[i]
	x := &item
	*x = ElementInfo{Document: p.Document, Element: e.ID, Placement: p.Key, Name: w.accessible, Role: e.Kind, Text: s.text(i), Action: e.Action, ScriptEvent: e.Control.ScriptEvent, Selection: w.selected().Key, Item: w.item, Owner: int(s.root.Player), Enabled: b.Enabled, Visible: b.Visible && b.Clip.W > 0 && b.Clip.H > 0, Interactive: s.eligible(i, true), Checked: w.checked, Open: w.open, Editing: w.editing, Invalid: w.edit != nil && w.edit.invalid, Value: w.value, Bounds: b.Bounds, Clip: b.Clip, Style: p.Style(h.state(key, s, i), nil)}
	h.applyPortrait(s, e.Appearance, &x.Style)
	x.Style.Sprite = h.Media(x.Style.Sprite)
	if h.scene != nil && e.Appearance.CaptionRegion != "" {
		top := e.Appearance.CaptionRegion == "top"
		c, ok := h.captionIn(x.Owner, top)
		x.Visible = x.Visible && ok
		x.Text = c.Text
		if x.Name == "" {
			x.Name = c.Text
		}
	} else if x.Name == "" {
		x.Name = s.accessibleName(i)
	}
	if w.bound != nil {
		x.Issue = w.bound.issue
		for j := range s.links {
			if s.links[j].index == i && x.Issue == "" {
				x.Issue = s.links[j].issue
			}
		}
		x.Invalid = x.Invalid || x.Issue != ""
	}
	if p.Parent >= 0 {
		x.Parent = s.template.Items[p.Parent].Key
	}
	if x.Visible && (e.Kind == "list" || e.Kind == "dropdown" && w.open) {
		x.FirstRow, x.VisibleRows = w.first, min(len(w.options)-w.first, s.window(i))
	}
	for j := range h.inputs {
		t := s.at(key, i)
		x.Focus[j], x.Capture[j] = h.inputs[j].focus == t, h.inputs[j].capture == t
	}
	return item
}
