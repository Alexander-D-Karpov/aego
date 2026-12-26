package editor

import (
	"cmp"
	"slices"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

// Check each explicit tab chain against the default order with one visit per vertex.
func (v *screenView) auditNavigation() {
	v.issues = map[elementID]string{}
	if v.problem != nil {
		return
	}
	var order []uidoc.Element
	var first elementID
	for _, e := range v.current.Elements {
		if !e.Control.Focusable || !e.Enabled || !e.Visible {
			continue
		}
		if first.IsZero() && e.Control.Initial {
			first = e.ID
		}
		order = append(order, e)
	}
	if len(order) == 0 {
		return
	}
	slices.SortStableFunc(order, func(a, b uidoc.Element) int { return cmp.Compare(a.Control.Order, b.Control.Order) })
	if first.IsZero() {
		first = order[0].ID
	}
	edges := map[elementID]elementID{}
	for i, e := range order {
		dst := e.FocusNext
		if dst.IsZero() {
			if i == len(order)-1 && e.Control.NoWrap {
				continue
			}
			dst = order[(i+1)%len(order)].ID
		}
		edges[e.ID] = dst
	}
	visited := map[elementID]int{}
	for id := first; !id.IsZero(); id = edges[id] {
		if j, ok := visited[id]; ok {
			if len(visited)-j < len(order) {
				for k, idx := range visited {
					if idx >= j {
						v.issues[k] = i18n.Tr("editor.gameui.loop", "Tab focus is trapped in a cycle.")
					}
				}
			}
			break
		}
		visited[id] = len(visited)
	}
	for _, e := range order {
		if _, ok := visited[e.ID]; !ok {
			v.issues[e.ID] = i18n.Tr("editor.gameui.unreachable", "Tab cannot reach this element from the initial focus.")
		}
	}
}
func (v *screenView) issue(e *uidoc.Element) string {
	if v.current != nil {
		if _, ok := v.current.Lookup(e.ID); ok {
			return v.issues[e.ID]
		}
	}
	return ""
}
func (p fields) linkButton(key, label string, id elementID) {
	ui := p.ui
	ui.PushID(key)
	defer ui.PopID()
	name := "•"
	if e, ok := p.current.Lookup(id); ok {
		name = e.Name + " · " + id.Short()
	}
	switch bar(ui, widgets.Field(ui, label), name, "×") {
	case 0:
		p.link = key
		p.tab = 0
		p.interact = false
	case 1:
		p.change(key, aetext.Value{})
		p.link = ""
	}
}
func (p fields) navigation() {
	e := p.e
	c := e.Control
	if !c.Focusable {
		widgets.LabelWrapped(p.ui, i18n.Tr("editor.gameui.unfocusable", "This element does not accept focus."), false)
		return
	}
	p.flag("initialFocus", i18n.Tr("editor.gameui.initial", "Initial focus"), c.Initial)
	p.flag("noWrap", i18n.Tr("editor.gameui.no_wrap", "Stop at ends"), c.NoWrap)
	p.number("tabOrder", i18n.Tr("editor.gameui.order", "Tab order"), float32(c.Order))
	widgets.LabelWrapped(p.ui, i18n.Tr("editor.gameui.pick_neighbor", "Choose a direction, then click the destination on the canvas. The cross restores automatic navigation."), false)
	p.linkButton("focusNext", "Tab", e.FocusNext)
	p.linkButton("focusPrevious", "Shift Tab", c.Previous)
	p.linkButton("focusLeft", "←", c.Left)
	p.linkButton("focusRight", "→", c.Right)
	p.linkButton("focusUp", "↑", c.Up)
	p.linkButton("focusDown", "↓", c.Down)
}
func (v *screenView) paintLinks(ui *core.Context) {
	idx := v.at(v.selected)
	if idx < 0 || idx >= len(v.boxes) {
		return
	}
	n := v.preview.Neighbors(idx)
	from := v.boxes[idx].Bounds.Center()
	for j, p := range v.tpl.Items {
		if j == idx {
			continue
		}
		label := ""
		switch p.Key {
		case n.Left:
			label = "←"
		case n.Right:
			label = "→"
		case n.Up:
			label = "↑"
		case n.Down:
			label = "↓"
		}
		if p.Key == n.Next {
			label += " Tab"
		}
		if p.Key == n.Previous {
			label += " ⇧Tab"
		}
		if label == "" {
			continue
		}
		b := v.boxes[j].Bounds
		end := b.Center()
		ui.Line(from, end, 2, ui.Theme.Accent)
		ui.List().RectOutline(b, ui.Theme.Accent, 2)
		r := mathx.Rect{X: end.X - 38, Y: end.Y - 10, W: 76, H: 20}
		ui.Rect(r, ui.Theme.Background)
		ui.TextIn(r, label, ui.Theme.Text, core.AlignCenter)
	}
}
