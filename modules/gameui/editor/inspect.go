package editor

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type inspectorState struct {
	choice         int
	editingBinding bool
	bar            widgets.ScrollState
	draft          core.ID
	value          float32
	element        elementID
	rev            uint64
	query          string
	state, rule    int
	color          mathx.Color
	themeKey       string
	binding        int
	data           uidoc.Binding
}
type fields struct {
	*screenView
	ui *core.Context
	e  *uidoc.Element
}

func (v *screenView) inspect(f *services.Frame, r mathx.Rect) {
	ui := f.UI
	ui.PushID("screen.properties")
	defer ui.PopID()
	a := &v.inspectors
	h := ui.Theme.RowHeight
	if widgets.Combo(ui, ui.ID("section"), mathx.Rect{X: r.X, Y: r.Y, W: r.W, H: h}, &v.section, v.inspectorList(), false) {
		v.scrollInspector = 0
		v.link = ""
	}
	r.Y += h + 4
	r.H -= h + 4
	if r.H <= 0 {
		return
	}
	e, ok := v.current.Lookup(v.selected)
	if !ok {
		return
	}
	if a.rev != v.rev || a.element != v.selected {
		*a = inspectorState{element: v.selected, rev: v.rev, choice: a.choice, query: a.query, state: a.state, rule: a.rule}
	}
	if ui.MouseOver(ui.ID("scroll"), r) {
		v.scrollInspector -= ui.ScrollY(3 * h)
	}
	v.scrollInspector = mathx.Clamp(v.scrollInspector, 0, max(0, v.heightInspector-r.H))
	if v.heightInspector > r.H {
		track := r
		track.X += r.W - 9
		track.W = 9
		r.W -= 10
		widgets.ScrollBar(ui, ui.ID("scrollbar"), track, &v.scrollInspector, v.heightInspector, r.H, &a.bar)
	}
	ui.PushClip(r)
	defer ui.PopClip()
	r.Y -= v.scrollInspector
	ui.Region(r)
	defer ui.PopCursor()
	ui.PushID(e.ID.String())
	defer ui.PopID()
	ui.PushID(v.inspectorList()[v.section])
	defer ui.PopID()
	p := fields{v, ui, &e}
	if i := v.at(e.ID); i >= 0 && i < len(v.boxes) {
		b := v.boxes[i].Bounds
		widgets.LabelDim(ui, fmt.Sprintf("%.1f, %.1f   ·   %.1f × %.1f px", b.X-v.device.X, b.Y-v.device.Y, b.W, b.H))
	}
	if reason := v.issue(&e); reason != "" {
		widgets.LabelWrapped(ui, reason, true)
	}
	switch {
	case v.section == 5:
		p.simulate()
	case v.locked[e.ID] || !v.writable():
		widgets.LabelWrapped(ui, e.Name+" · "+e.Kind+" · "+e.ID.String(), false)
		if e.Text != "" {
			widgets.LabelWrapped(ui, i18n.Tr("editor.gameui.text", "Text")+" · "+e.Text, false)
		}
		if e.Action != "" {
			widgets.LabelWrapped(ui, i18n.Tr("editor.gameui.action", "Action")+" · "+e.Action, false)
		}
		for _, b := range e.Bindings {
			widgets.LabelWrapped(ui, b.Target+" ← "+b.Source+" · "+b.Path+" ("+b.Mode+")", false)
		}
		widgets.LabelWrapped(ui, i18n.Tr("editor.gameui.frozen", "Editing is locked. Unlock the item or return to Edit mode."), false)
	case v.section == 0:
		v.properties(f)
		p.control()
	case v.section == 1:
		p.layout()
	case v.section == 2:
		p.style()
	case v.section == 3:
		p.bindings()
	case v.section == 4:
		p.navigation()
	}
	v.heightInspector = ui.Cursor().Y - r.Y + ui.Theme.Padding
}
func (p fields) flag(key, label string, x bool) {
	if widgets.Checkbox(p.ui, label, &x) {
		p.change(key, aetext.Bool(x))
	}
}
func (p fields) text(key, label, x string) {
	if _, done := widgets.TextFieldRect(p.ui, p.ui.ID(key), widgets.Field(p.ui, label), &x, false); done {
		p.change(key, aetext.String(x))
	}
}
func (p fields) options(key, label, now string, names ...string) (string, bool) {
	idx := max(0, slices.Index(names, now))
	if widgets.Combo(p.ui, p.ui.ID(key), widgets.Field(p.ui, label), &idx, names, false) {
		return names[idx], true
	}
	return now, false
}
func (p fields) enum(key, label, now string, names ...string) {
	if x, changed := p.options(key, label, now, names...); changed {
		p.change(key, aetext.Ident(x))
	}
}
func (p fields) numbers(key, label string, x ...float32) bool {
	ui, a := p.ui, &p.inspectors
	row := widgets.Field(ui, label)
	if len(x) > 2 {
		row = ui.Cursor().Next(0)
	}
	row.W = (row.W+2)/float32(len(x)) - 2
	for i, val := range x {
		id := core.IDSeq(ui.ID(key), i)
		if a.draft == id {
			val = a.value
		}
		edit := widgets.DragFloat32(ui, id, row, &val, widgets.NumberOpts{Speed: .1, Prec: 2})
		if edit.Changed {
			a.draft, a.value = id, val
		}
		if edit.End && a.draft == id {
			a.draft = 0
			x[i] = val
			return true
		}
		row.X += row.W + 2
	}
	return false
}
func (p fields) number(key, label string, x ...float32) {
	if !p.numbers(key, label, x...) {
		return
	}
	list := make([]aetext.Value, len(x))
	for i, y := range x {
		list[i] = aetext.Float32(y)
		switch key {
		case "columns", "tabOrder", "slice", "maxLength", "maxLines":
			list[i] = aetext.Int(int64(y))
		}
	}
	if len(x) == 1 {
		p.change(key, list[0])
	} else {
		p.change(key, aetext.List(list...))
	}
}
func (p fields) flow(x string) {
	ui, e := p.screenView, p.e
	key, rev := e.ID, p.rev
	apply := func(choice int) {
		if choice == 0 && ui.rev == rev && key == ui.selected && ui.writable() {
			ui.change("flow", aetext.Ident(x))
		}
	}
	if len(e.Children) == 0 {
		apply(0)
		return
	}
	ui.ed.Ask(context.Question{Title: i18n.Tr("editor.gameui.change_flow", "Change layout?"),
		Message: fmt.Sprintf("%s → %s\n%d · %s", e.Layout.Flow, x, len(e.Children), i18n.Tr("editor.gameui.flow_warning", "Child positions will be recalculated. Free offsets stay in the document.")),
		Buttons: []string{i18n.Tr("editor.gameui.apply", "Apply"), i18n.Tr("editor.art.cancel", "Cancel")}, SafeChoice: true, Then: apply})
}
func (p fields) hierarchy() {
	e, ui := p.e, p.ui
	parent, _ := p.current.Parent(e.ID)
	if parent.IsZero() {
		return
	}
	var names []string
	var candidates []elementID
	selected := 0
	for _, q := range p.current.Elements {
		k, _ := uidoc.Describe(q.Kind)
		if !k.Container || q.ID == e.ID || p.locked[q.ID] {
			continue
		}
		if q.ID == parent {
			selected = len(names)
		}
		names = append(names, q.Name+" · "+q.ID.Short())
		candidates = append(candidates, q.ID)
	}
	if len(names) > 0 && widgets.Combo(ui, ui.ID("parent"), widgets.Field(ui, i18n.Tr("editor.gameui.parent", "Parent")), &selected, names, false) {
		dest, _ := p.current.Lookup(candidates[selected])
		p.commit(p.current.Move(e.ID, dest.ID, len(dest.Children)))
	}
	if par, _ := p.current.Lookup(parent); par.Layout.Managed() {
		widgets.LabelWrapped(ui, par.Name+" · "+par.Layout.Flow+"\n"+i18n.Tr("editor.gameui.managed", "Layout controls child positions and distributes available space."), false)
		return
	}
	preset := 0
	if widgets.Combo(ui, ui.ID("pin"), widgets.Field(ui, i18n.Tr("editor.gameui.anchors", "Anchors")), &preset, []string{
		"…",
		i18n.Tr("editor.gameui.pin_nw", "Top left"),
		i18n.Tr("editor.gameui.pin_n", "Top center"),
		i18n.Tr("editor.gameui.pin_ne", "Top right"),
		i18n.Tr("editor.gameui.pin_w", "Middle left"),
		i18n.Tr("editor.gameui.pin_middle", "Center"),
		i18n.Tr("editor.gameui.pin_e", "Middle right"),
		i18n.Tr("editor.gameui.pin_sw", "Bottom left"),
		i18n.Tr("editor.gameui.pin_s", "Bottom center"),
		i18n.Tr("editor.gameui.pin_se", "Bottom right"),
		i18n.Tr("editor.gameui.pin_wide", "Stretch horizontally"),
		i18n.Tr("editor.gameui.pin_tall", "Stretch vertically"),
		i18n.Tr("editor.gameui.pin_full", "Stretch both ways"),
	}, false) && preset > 0 {
		a := mathx.Vec2{X: float32((preset-1)%3) * .5, Y: float32((preset-1)/3) * .5}
		b := a
		if preset > 9 {
			a, b = mathx.Vec2{X: .5, Y: .5}, mathx.Vec2{X: .5, Y: .5}
			if preset != 11 {
				a.X = 0
				b.X = 1
			}
			if preset != 10 {
				a.Y = 0
				b.Y = 1
			}
		}
		p.anchor(a, b, a.Add(b).Scale(.5))
	}
	for _, axis := range []string{"X", "Y"} {
		ui.PushID(axis)
		if i := bar(ui, widgets.Field(ui, axis),
			i18n.Tr("editor.gameui.align_start", "Start"),
			i18n.Tr("editor.gameui.align_middle", "Center"),
			i18n.Tr("editor.gameui.align_end", "End"),
			i18n.Tr("editor.gameui.align_spacing", "Space"),
		); i >= 0 {
			p.align(axis == "Y", i)
		}
		ui.PopID()
	}
	if e.Layout.Anchored {
		x := e.Layout.Offset
		p.number("offsets", i18n.Tr("editor.gameui.offsets", "Offsets"), x.Left, x.Top, x.Right, x.Bottom)
	} else {
		b := e.Bounds
		p.number("rect", "X  Y  W  H", b.X, b.Y, b.W, b.H)
	}
}
func (p fields) layout() {
	p.hierarchy()
	l := p.e.Layout
	if k, _ := uidoc.Describe(p.e.Kind); k.Container {
		if x, ok := p.options("flow", i18n.Tr("editor.gameui.flow", "Layout mode"), l.Flow, "free", "overlay", "row", "column", "grid", "scroll"); ok {
			p.flow(x)
		}
		p.enum("align", i18n.Tr("editor.gameui.align", "Align"), l.Align, "start", "center", "end", "stretch")
		p.enum("justify", i18n.Tr("editor.gameui.justify", "Justify"), l.Justify, "start", "center", "end")
		p.number("gap", i18n.Tr("editor.gameui.gap", "Spacing"), l.Gap)
		if l.Flow == "grid" {
			p.number("columns", i18n.Tr("editor.gameui.columns", "Columns"), float32(l.Columns))
			p.number("minColumn", i18n.Tr("editor.gameui.min_column", "Min column"), l.MinColumn)
		}
		p.number("columnBelow", i18n.Tr("editor.gameui.breakpoint", "Stack below"), l.ColumnBelow)
		x := l.Padding
		p.number("padding", i18n.Tr("editor.gameui.padding", "Padding"), x.Left, x.Top, x.Right, x.Bottom)
	}
	p.enum("overflow", i18n.Tr("editor.gameui.overflow", "Overflow"), l.Overflow, "clip", "shrink", "wrap", "scroll")
	p.enum("width", i18n.Tr("editor.gameui.width", "Width"), l.X.Mode, "fixed", "auto", "fill", "percent")
	p.enum("height", i18n.Tr("editor.gameui.height", "Height"), l.Y.Mode, "fixed", "auto", "fill", "percent")
	p.number("preferred", i18n.Tr("editor.gameui.preferred", "Preferred"), l.X.Preferred, l.Y.Preferred)
	p.number("min", i18n.Tr("editor.gameui.min", "Minimum"), l.X.Min, l.Y.Min)
	p.number("max", i18n.Tr("editor.gameui.max", "Maximum"), l.X.Max, l.Y.Max)
	p.number("percent", "%", l.X.Percent, l.Y.Percent)
	p.number("weight", i18n.Tr("editor.gameui.weight", "Weight"), l.X.Weight, l.Y.Weight)
	p.number("shrink", i18n.Tr("editor.gameui.shrink", "Shrink"), l.X.Shrink, l.Y.Shrink)
	p.number("aspect", i18n.Tr("editor.gameui.aspect", "Aspect ratio"), l.Aspect)
	p.number("hideBelow", i18n.Tr("editor.gameui.hide_below", "Hide below"), l.HideBelow)
	p.flag("fullBleed", i18n.Tr("editor.gameui.bleed", "Full bleed"), l.FullBleed)
	m := l.Margin
	p.number("margin", i18n.Tr("editor.gameui.margin", "Margin"), m.Left, m.Top, m.Right, m.Bottom)
}
