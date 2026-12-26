package editor

import (
	"fmt"
	"math"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (v *screenView) pick(mouse mathx.Vec2, cycle bool) elementID {
	var first elementID
	next := !cycle
	for i := len(v.boxes) - 1; i >= 0; i-- {
		b := v.boxes[i]
		p := v.tpl.Items[i]
		id := p.Element.ID
		if p.Document != v.doc.Asset || !b.Visible || !b.Clip.Contains(mouse) || v.locked[id] {
			continue
		}
		if first.IsZero() {
			first = id
		}
		if next {
			return id
		}
		next = id == v.selected
	}
	return first
}

func (v *screenView) resolveGesture(m mathx.Vec2, free bool) map[elementID]uidoc.FrameEdit {
	g := &v.gesture
	delta := m.Sub(g.start).Scale(1 / max(.001, v.scale))
	if delta == (mathx.Vec2{}) {
		return nil
	}
	edits := make(map[elementID]uidoc.FrameEdit, len(g.originals))
	if v.showSnap && !free && g.mode == "move" {
		if x, ok := g.originals[v.selected]; ok {
			delta = v.snap(x.Bounds, delta)
		}
	} else {
		g.guideX, g.guideY = -1, -1
	}
	for id, x := range g.originals {
		b := &x.Bounds
		switch g.mode {
		case "size":
			x.Resize = true
			b.W, b.H = max(1, b.W+delta.X), max(1, b.H+delta.Y)
		case "pivot":
			e, _ := v.current.Lookup(id)
			x.Reanchor = true
			x.AnchorMin, x.AnchorMax = e.Layout.AnchorMin, e.Layout.AnchorMax
			x.Pivot = mathx.Vec2{X: mathx.Clamp(e.Layout.Pivot.X+delta.X/max(1, b.W), 0, 1), Y: mathx.Clamp(e.Layout.Pivot.Y+delta.Y/max(1, b.H), 0, 1)}
		default:
			b.X += delta.X
			b.Y += delta.Y
		}
		edits[id] = x
	}
	return edits
}

func (v *screenView) screenRect(r mathx.Rect) mathx.Rect {
	return mathx.Rect{X: v.device.X + r.X*v.scale, Y: v.device.Y + r.Y*v.scale, W: r.W * v.scale, H: r.H * v.scale}
}
func knob(p mathx.Vec2) mathx.Rect { return mathx.Rect{X: p.X - 4, Y: p.Y - 4, W: 8, H: 8} }
func pivotAt(b mathx.Rect, p mathx.Vec2) mathx.Rect {
	return knob(mathx.Vec2{X: b.X + p.X*b.W, Y: b.Y + p.Y*b.H})
}
func (v *screenView) handles(ui *core.Context) string {
	mode := ""
	for i, b := range v.boxes {
		p := v.tpl.Items[i]
		if !v.selectedID(p.Element.ID) || p.Document != v.doc.Asset || !b.Visible {
			continue
		}
		ui.List().RectOutline(b.Bounds, ui.Theme.Accent, 2)
		if i == 0 || p.Element.ID != v.selected || v.locked[v.selected] || v.tpl.Items[p.Parent].Element.Layout.Managed() {
			continue
		}
		size := knob(mathx.Vec2{X: b.Bounds.X + b.Bounds.W, Y: b.Bounds.Y + b.Bounds.H})
		pivot := pivotAt(b.Bounds, p.Element.Layout.Pivot)
		ui.Rect(pivot, ui.Theme.Text)
		ui.Rect(size, ui.Theme.Accent)
		switch {
		case size.Contains(ui.Mouse()):
			mode = "size"
			ui.SetCursorShape(core.CursorResizeNWSE)
		case pivot.Contains(ui.Mouse()):
			mode = "pivot"
			ui.SetCursorShape(core.CursorMove)
		}
	}
	return mode
}
func (v *screenView) canvasKeys(ui *core.Context) {
	if !v.canvasFocus || ui.WantsKeyboard() || ui.ModalActive() || !v.writable() {
		return
	}
	if ui.Mods().Primary() {
		return
	}
	if ui.KeyPressed(input.KeyBackspace) {
		parent, _ := v.current.Parent(v.selected)
		v.choose(parent, false)
		return
	}
	step := float32(1)
	if ui.Mods().Has(input.ModShift) {
		step = 10
	}
	var delta mathx.Vec2
	switch {
	case ui.KeyRepeat(input.KeyLeft):
		delta.X = -step
	case ui.KeyRepeat(input.KeyRight):
		delta.X = step
	case ui.KeyRepeat(input.KeyUp):
		delta.Y = -step
	case ui.KeyRepeat(input.KeyDown):
		delta.Y = step
	default:
		return
	}
	if parent, _ := v.current.Parent(v.selected); !parent.IsZero() {
		if e, _ := v.current.Lookup(parent); e.Layout.Managed() {
			if delta.X+delta.Y < 0 {
				v.reorder(-1)
			} else {
				v.reorder(1)
			}
			return
		}
	}
	set := v.frames()
	if len(set) == 0 {
		return
	}
	for id, f := range set {
		f.Bounds.X += delta.X
		f.Bounds.Y += delta.Y
		set[id] = f
	}
	v.commit(v.current.Reframe(set))
}
func (v *screenView) reorderAt(ui *core.Context, done bool) {
	parent, old := v.current.Parent(v.selected)
	e, _ := v.current.Lookup(parent)
	horizontal := e.Layout.Flow == "row" || e.Layout.Flow == "grid"
	dest := old
	var a, b mathx.Vec2
	var best float32
	found := false
	for k, id := range e.Children {
		j := v.at(id)
		if j < 0 || !v.boxes[j].Visible {
			continue
		}
		r := v.boxes[j].Bounds
		for side := range 2 {
			x, y := r.X, r.Y
			if horizontal {
				x += float32(side) * r.W
			} else {
				y += float32(side) * r.H
			}
			start, end := mathx.Vec2{X: x, Y: y}, mathx.Vec2{X: x + r.W, Y: y + r.H}
			if horizontal {
				end.X = x
			} else {
				end.Y = y
			}
			dist := ui.Mouse().Sub(start.Add(end).Scale(.5)).Len()
			if !found || dist < best {
				found, best, a, b = true, dist, start, end
				dest = k + side
				if dest > old {
					dest--
				}
			}
		}
	}
	if found {
		ui.Line(a, b, 3, ui.Theme.Accent)
	}
	if done && dest != old {
		v.commit(v.current.Move(v.selected, parent, dest))
	}
}
func (v *screenView) interactCanvas(f *services.Frame) {
	ui := f.UI
	id := ui.ID("screen.canvas")
	g := &v.gesture
	m := ui.Mouse()
	mode := v.handles(ui)
	if g.mode != "" && (g.rev != v.rev || ui.KeyPressed(input.KeyEscape) || ui.Active() != id || !v.writable() || !ui.MouseDown(input.MouseLeft) && !ui.MouseReleased(input.MouseLeft)) {
		if ui.Active() == id {
			ui.ReleaseMouse()
		}
		*g = dragState{}
		return
	}
	if ui.Pressed(id, v.canvas) {
		v.canvasFocus = true
		if mode == "" {
			hit := v.pick(m, ui.Mods().Has(input.ModAlt))
			if !hit.IsZero() && v.link != "" && hit != v.selected {
				dst, _ := v.current.Lookup(hit)
				if v.link != "target" && !dst.Control.Focusable {
					v.errorEdit = fmt.Errorf("%s", i18n.Tr("editor.gameui.unfocusable", "This element does not accept focus."))
					return
				}
				v.change(v.link, aetext.NodeRef(hit.String()))
				v.link = ""
				return
			}
			add := ui.Mods().Has(input.ModShift)
			if add || !v.selectedID(hit) || ui.Mods().Has(input.ModAlt) {
				v.choose(hit, add)
			}
			if add || hit.IsZero() {
				return
			}
			mode = "move"
		}
		if !v.unlocked() {
			return
		}
		parent, _ := v.current.Parent(v.selected)
		if e, _ := v.current.Lookup(parent); e.Layout.Managed() {
			mode = "sort"
		}
		*g = dragState{mode: mode, rev: v.rev, start: m}
		if mode != "sort" {
			g.originals = v.frames()
		}
		ui.CaptureMouse(id)
	}
	if g.mode == "" {
		if f.Focused {
			v.canvasKeys(ui)
		}
		return
	}
	end := ui.MouseReleased(input.MouseLeft)
	if g.mode == "sort" {
		v.reorderAt(ui, end)
	} else {
		edits := v.resolveGesture(m, ui.Mods().Has(input.ModAlt))
		for _, x := range edits {
			r := v.screenRect(x.Bounds)
			ui.List().RectOutline(r, ui.Theme.Text, 1)
			if x.Reanchor {
				ui.Rect(pivotAt(r, x.Pivot), ui.Theme.Accent)
			}
		}
		if len(edits) > 0 {
			if g.guideX >= 0 {
				x := v.device.X + g.guideX*v.scale
				ui.Line(mathx.Vec2{X: x, Y: v.canvas.Y}, mathx.Vec2{X: x, Y: v.canvas.Y + v.canvas.H}, 1, ui.Theme.Accent)
			}
			if g.guideY >= 0 {
				y := v.device.Y + g.guideY*v.scale
				ui.Line(mathx.Vec2{X: v.canvas.X, Y: y}, mathx.Vec2{X: v.canvas.X + v.canvas.W, Y: y}, 1, ui.Theme.Accent)
			}
			if end {
				v.commit(v.current.Reframe(edits))
			}
		}
	}
	if end {
		ui.ReleaseMouse()
		*g = dragState{}
	}
}

func (v *screenView) paintCanvas(f *services.Frame, area mathx.Rect) error {
	ui := f.UI
	v.canvas = area
	ui.Rect(area, ui.Theme.Background)
	ui.PushClip(area)
	defer ui.PopClip()
	size := v.current.Size
	switch v.deviceIndex {
	case 1:
		size = mathx.Vec2{X: 1920, Y: 1080}
	case 2:
		size = mathx.Vec2{X: 844, Y: 390}
	case 3:
		size = mathx.Vec2{X: 1024, Y: 768}
	case 4:
		size = mathx.Vec2{X: 3440, Y: 1440}
	}
	if v.portrait {
		size.X, size.Y = size.Y, size.X
	}
	if v.split {
		size.X *= .5
	}
	fit := max(.001, min((area.W-28)/size.X, (area.H-28)/size.Y))
	if v.zoom == 0 {
		v.zoom = 1
	}
	if !v.interact && ui.MouseOver(ui.ID("canvas-view"), area) && v.gesture.mode == "" {
		if wheel := ui.ScrollY(1); wheel != 0 {
			z := mathx.Clamp(v.zoom*float32(math.Pow(1.125, float64(mathx.Clamp(wheel, -6, 6)))), .05, max(40, 1/fit))
			offset := ui.Mouse().Sub(area.Center())
			v.pan = offset.Sub(offset.Sub(v.pan).Scale(z / v.zoom))
			v.zoom = z
		}
		if ui.MouseDown(input.MouseMiddle) {
			v.pan = v.pan.Add(ui.MouseDelta())
			ui.SetCursorShape(core.CursorMove)
		}
	}
	scale := v.zoom * fit
	wh := size.Scale(scale)
	topleft := area.Center().Sub(wh.Scale(.5)).Add(v.pan)
	v.device = mathx.Rect{X: topleft.X, Y: topleft.Y, W: wh.X, H: wh.Y}
	area = v.device
	ui.Rect(area, mathx.ColorRGB8(15, 28, 46))
	ui.PushClip(area)
	var src asset.Resolver
	if v.ed.Loader != nil {
		src = v.ed.Loader
	}
	var safe [4]float32
	if v.showSafe {
		safe = [4]float32{size.X * .06, size.Y * .05, size.X * .04, size.Y * .05}
	}
	o := gameui.PreviewOptions{Size: size, Safe: safe, Interact: v.interact, Gamepad: v.controller, Player: v.player, Contrast: v.contrast, Density: v.density, TextScale: v.textScale, Generation: v.sampleVersion, Inputs: v.sample}
	if i := v.at(v.selected); i >= 0 && !v.interact {
		o.Reveal = v.tpl.Items[i].Key
		if v.section == 2 {
			o.State = styleStates[v.inspectors.state]
		}
	}
	v.localize(&o)
	v.preview.Configure(o)
	var err error
	v.boxes, err = v.preview.Draw(ui.List(), area, scale, v.boxes, v.tpl, v.ed.Engine, v.ed.Renderer, src)
	v.scale = v.preview.Scale()
	dt := max(0, min(.1, float32(f.Now-v.now)))
	v.now = f.Now
	if v.interact && f.Focused && !ui.ModalActive() && !ui.WantsKeyboard() && (v.canvasFocus || ui.Hit(area)) {
		v.preview.Interact(ui.Input(), area, dt)
	}
	ui.PopClip()
	ui.Outline(area, ui.Theme.Border)
	if v.showSafe {
		ui.Outline(mathx.Rect{X: area.X + safe[0]*scale, Y: area.Y + safe[1]*scale, W: area.W * .9, H: area.H * .9}, ui.Theme.Accent)
	}
	if !v.interact && len(v.boxes) == len(v.tpl.Items) {
		v.interactCanvas(f)
		if v.section == 4 {
			v.paintLinks(ui)
		}
		if v.chosenKind != "" {
			m := ui.Mouse()
			r := mathx.Rect{X: m.X - 60, Y: m.Y - 14, W: 120, H: 28}
			ui.Rect(r, ui.Theme.Background)
			ui.Outline(r, ui.Theme.Accent)
			ui.TextIn(r, v.chosenKind, ui.Theme.Text, core.AlignCenter)
		}
		if v.link != "" {
			ui.TextIn(v.canvas, v.link, ui.Theme.Accent, core.AlignCenter)
		}
	}
	return err
}

func bar(c *core.Context, r mathx.Rect, labels ...string) int {
	w := (r.W - 2*float32(len(labels)-1)) / float32(len(labels))
	for i, text := range labels {
		if widgets.ButtonRect(c, core.IDSeq(c.ID("bar"), i), mathx.Rect{X: r.X + float32(i)*(w+2), Y: r.Y, W: w, H: r.H}, text) {
			return i
		}
	}
	return -1
}
func (v *screenView) toolbar(ui *core.Context, r mathx.Rect) {
	mode := i18n.Tr("editor.gameui.interact", "Interact")
	if v.interact {
		mode = i18n.Tr("editor.gameui.edit", "Edit")
	}
	labels := []string{mode, i18n.Tr("editor.gameui.fit", "Fit"), "100%"}
	if r.W > 398 {
		labels = append(labels, i18n.Tr("editor.gameui.snap", "Snap"), i18n.Tr("editor.gameui.parent", "Parent"))
	}
	if r.W > 620 {
		labels = append(labels, i18n.Tr("editor.gameui.duplicate", "Duplicate"), i18n.Tr("editor.gameui.delete", "Delete"))
	}
	if v.showSnap && len(labels) > 3 {
		labels[3] = "✓ " + labels[3]
	}
	ui.PushID("actions")
	switch bar(ui, r, labels...) {
	case 0:
		v.interact = !v.interact
		v.canvasFocus = false
		v.link = ""
	case 1:
		v.zoom = 1
		v.pan = mathx.Vec2{}
	case 2:
		if v.scale > 0 {
			v.zoom /= v.scale
			v.pan = mathx.Vec2{}
		}
	case 3:
		v.showSnap = !v.showSnap
	case 4:
		p, _ := v.current.Parent(v.selected)
		v.choose(p, false)
	case 5:
		v.cloneGroup(true)
	case 6:
		v.remove()
	}
	ui.PopID()
}

func (v *screenView) inspectorList() []string {
	return []string{i18n.Tr("editor.gameui.properties", "Properties"), i18n.Tr("editor.gameui.layout", "Layout"), i18n.Tr("editor.gameui.style", "Style"), i18n.Tr("editor.gameui.binding", "Binding"), i18n.Tr("editor.gameui.navigation", "Navigation"), i18n.Tr("editor.gameui.simulation", "Preview")}
}

func (v *screenView) draw(f *services.Frame, area mathx.Rect) {
	ui := f.UI
	v.refresh()
	if v.problem != nil {
		widgets.LabelWrapped(ui, v.problem.Error(), true)
		return
	}
	if area.W < 100 || area.H < 80 {
		return
	}
	if v.copy == nil {
		v.copy = &selectionCopy{}
	}
	if v.locked == nil {
		v.locked = map[elementID]bool{}
		v.folded = map[elementID]bool{}
	}
	if ui.MousePressed(input.MouseLeft) {
		v.canvasFocus = v.canvas.Contains(ui.Mouse())
	}
	if ui.KeyPressed(input.KeyEscape) {
		v.link = ""
		v.chosenKind = ""
	}
	v.extra = slices.DeleteFunc(v.extra, func(id elementID) bool { _, ok := v.current.Lookup(id); return !ok || id == v.selected })
	row := ui.Theme.RowHeight
	header := mathx.Rect{X: area.X, Y: area.Y, W: area.W, H: row}
	compact := area.W < 790
	if compact {
		header.W *= .6
	}
	v.toolbar(ui, header)
	area.Y += row + 4
	area.H -= row*2 + 8
	left, right := area, area
	left.W = min(235, area.W*.23)
	right.W = min(340, area.W*.31)
	right.X = area.X + area.W - right.W
	canvas := area
	if compact {
		choices := []string{i18n.Tr("editor.gameui.canvas", "Canvas"), i18n.Tr("editor.gameui.tree", "Tree"), i18n.Tr("editor.gameui.properties", "Properties")}
		widgets.Combo(ui, ui.ID("compact"), mathx.Rect{X: header.X + header.W + 4, Y: header.Y, W: area.W - header.W - 4, H: row}, &v.tab, choices, false)
		left, right = area, area
	} else {
		canvas.X += left.W + 4
		canvas.W -= left.W + right.W + 8
	}
	if !compact || v.tab == 1 {
		v.tree(ui, left)
	}
	var drawErr error
	if !compact || v.tab == 0 {
		drawErr = v.paintCanvas(f, canvas)
	}
	if !compact || v.tab == 2 {
		v.inspect(f, right)
	}
	info := fmt.Sprintf("%.0f%%   ·   %s   ·   %d", v.scale*100, v.selected.Short(), len(v.extra)+1)
	if v.interact {
		info += "   " + v.preview.LastAction()
		if event := v.preview.LastScriptEvent(); event != "" {
			info += " → " + event
		}
	}
	col := ui.Theme.TextDim
	if err := v.doc.WorkingPreview.Error; err != "" {
		info = err
		col = ui.Theme.Accent
	}
	for _, err := range []error{drawErr, v.errorEdit} {
		if err != nil {
			info = err.Error()
			col = ui.Theme.Accent
		}
	}
	ui.TextIn(mathx.Rect{X: area.X, Y: area.Y + area.H + 4, W: area.W, H: row}, info, col, core.AlignLeft)
}
