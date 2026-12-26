package editor

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/uidoc"
)

type elementID = uidoc.ElementID
type selectionCopy struct {
	source *uidoc.Document
	roots  []elementID
}
type dragState struct {
	mode           string
	start          mathx.Vec2
	rev            uint64
	originals      map[elementID]uidoc.FrameEdit
	guideX, guideY float32
}
type authoring struct {
	extra                                                                            []elementID
	locked, folded                                                                   map[elementID]bool
	copy                                                                             *selectionCopy
	gesture                                                                          dragState
	canvas, device                                                                   mathx.Rect
	pan                                                                              mathx.Vec2
	zoom, scale, scrollTree, scrollPalette, scrollInspector, heightInspector         float32
	tab, section, deviceIndex, player                                                int
	interact, controller, contrast, showSafe, showSnap, portrait, split, canvasFocus bool
	chosenKind, link                                                                 string
	now                                                                              float64
	textScale, density                                                               float32
	sample                                                                           map[string]schema.Value
	sampleVersion                                                                    uint64
	inspectors                                                                       inspectorState
	viewOrder                                                                        []int
	depth                                                                            []int
}

func (v *screenView) selection() []elementID { return append([]elementID{v.selected}, v.extra...) }
func (v *screenView) selectedID(id elementID) bool {
	return v.selected == id || slices.Contains(v.extra, id)
}
func (v *screenView) choose(id elementID, add bool) {
	if id.IsZero() {
		return
	}
	if !add {
		v.extra = v.extra[:0]
	} else if v.selected != id {
		if j := slices.Index(v.extra, id); j >= 0 {
			v.extra = slices.Delete(v.extra, j, j+1)
			return
		}
		if !v.selected.IsZero() {
			v.extra = append(v.extra, v.selected)
		}
	}
	v.selected = id
	v.scrollInspector = 0
}
func (v *screenView) writable() bool {
	return v.current != nil && v.problem == nil && !v.doc.Source.ReadOnly && !v.doc.Source.Conflict && !v.ed.Docs.InPlay() && v.rev == v.doc.Source.Code.Rev()
}
func (v *screenView) commit(next *uidoc.Document, err error) bool {
	if err == nil && next != nil {
		if !v.writable() {
			return false
		}
		err = Apply(v.ed, v.doc, v.rev, next.Text())
	}
	v.errorEdit = err
	return err == nil && next != nil
}
func (v *screenView) change(field string, x aetext.Value) {
	if v.locked[v.selected] || !v.writable() {
		return
	}
	v.commit(v.current.Change(v.selected, func(n *aetext.Node) {
		if x.Kind == aetext.VInvalid {
			n.RemoveField(field)
		} else {
			n.SetField(field, x)
		}
	}))
}
func (v *screenView) at(id elementID) int {
	for i, p := range v.tpl.Items {
		if p.Element.ID == id && p.Document == v.doc.Asset {
			return i
		}
	}
	return -1
}
func (v *screenView) parentOrContainer(id elementID) elementID {
	e, ok := v.current.Lookup(id)
	if ok {
		k, _ := uidoc.Describe(e.Kind)
		if k.Container {
			return id
		}
		parent, _ := v.current.Parent(id)
		if !parent.IsZero() {
			return parent
		}
	}
	return v.current.Root
}
func (v *screenView) add(kind string, where mathx.Vec2) {
	parent := v.parentOrContainer(v.selected)
	if !v.writable() || v.locked[parent] {
		return
	}
	if kind == "include" {
		v.pickInclude(parent)
		return
	}
	r := mathx.Rect{X: 16, Y: 16, W: 152, H: 40}
	k, _ := uidoc.Describe(kind)
	if k.Container || kind == "list" {
		r.W, r.H = 280, 160
	}
	if i := v.at(parent); i >= 0 && i < len(v.boxes) && v.scale > 0 {
		b := v.boxes[i].Bounds
		if b.Contains(where) {
			r.X = (where.X-b.X)/v.scale - r.W/2
			r.Y = (where.Y-b.Y)/v.scale - r.H/2
		}
	}
	e, _ := v.current.Lookup(parent)
	next, id, err := v.current.Insert(parent, len(e.Children), kind, r, nil)
	if v.commit(next, err) {
		v.choose(id, false)
	}
}
func (v *screenView) cloneGroup(duplicate bool) {
	if !v.writable() {
		return
	}
	src := *v.copy
	parent := v.parentOrContainer(v.selected)
	if duplicate {
		src = selectionCopy{v.current, v.selection()}
		parent, _ = v.current.Parent(v.selected)
	}
	if src.source == nil || parent.IsZero() || v.locked[parent] {
		return
	}
	e, _ := v.current.Lookup(parent)
	next, m, err := src.source.CopyManyTo(src.roots, v.current, parent, len(e.Children))
	if v.commit(next, err) {
		for j, id := range src.roots {
			v.choose(m[id], j > 0)
		}
	}
}
func (v *screenView) unlocked() bool {
	if !v.writable() {
		return false
	}
	for _, id := range v.selection() {
		if id == v.current.Root || v.locked[id] {
			return false
		}
	}
	return true
}
func (v *screenView) remove() {
	if !v.unlocked() {
		return
	}
	p, _ := v.current.Parent(v.selected)
	if v.commit(v.current.DeleteMany(v.selection())) {
		v.choose(p, false)
	}
}
func (v *screenView) reorder(delta int) {
	if !v.unlocked() {
		return
	}
	parent, index := v.current.Parent(v.selected)
	e, ok := v.current.Lookup(parent)
	if !ok || index+delta < 0 || index+delta >= len(e.Children) {
		return
	}
	v.commit(v.current.Move(v.selected, parent, index+delta))
}
func (v *screenView) frames() map[elementID]uidoc.FrameEdit {
	if !v.unlocked() || v.scale <= 0 {
		return nil
	}
	set := map[elementID]uidoc.FrameEdit{}
	local := func(r mathx.Rect) mathx.Rect {
		return mathx.Rect{X: (r.X - v.device.X) / v.scale, Y: (r.Y - v.device.Y) / v.scale, W: r.W / v.scale, H: r.H / v.scale}
	}
	for _, id := range v.selection() {
		i := v.at(id)
		if i <= 0 || i >= len(v.boxes) {
			return nil
		}
		p := v.tpl.Items[i].Parent
		covered := false
		for j := p; j >= 0; j = v.tpl.Items[j].Parent {
			if v.selectedID(v.tpl.Items[j].Element.ID) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		layout := v.tpl.Items[p].Element.Layout
		if layout.Managed() {
			v.errorEdit = fmt.Errorf("%s · %s", v.tpl.Items[p].Element.Name, i18n.Tr("editor.gameui.managed", "Layout controls child positions and distributes available space."))
			return nil
		}
		set[id] = uidoc.FrameEdit{Parent: layout.Interior(local(v.boxes[p].Bounds)), Bounds: local(v.boxes[i].Bounds)}
	}
	return set
}
func (v *screenView) anchor(min, max, pivot mathx.Vec2) {
	set := v.frames()
	if len(set) == 0 {
		return
	}
	for id, x := range set {
		x.AnchorMin, x.AnchorMax, x.Pivot, x.Reanchor = min, max, pivot, true
		set[id] = x
	}
	v.commit(v.current.Reframe(set))
}
func (v *screenView) align(vertical bool, side int) {
	set := v.frames()
	if len(set) == 0 {
		return
	}
	var order []elementID
	for _, id := range v.selection() {
		if _, ok := set[id]; ok {
			order = append(order, id)
		}
	}
	get := func(x mathx.Rect) (float32, float32) {
		if vertical {
			return x.Y, x.H
		}
		return x.X, x.W
	}
	slices.SortStableFunc(order, func(a, b elementID) int {
		x, _ := get(set[a].Bounds)
		y, _ := get(set[b].Bounds)
		return cmp.Compare(x, y)
	})
	start, _ := get(set[order[0]].Bounds)
	end, total := start, float32(0)
	for _, id := range order {
		x, w := get(set[id].Bounds)
		end = max(end, x+w)
		total += w
	}
	if len(order) == 1 {
		x, w := get(set[order[0]].Parent)
		start, end = x, x+w
	}
	gap := (end - start - total) / float32(max(1, len(order)-1))
	next := start
	for _, id := range order {
		f := set[id]
		_, w := get(f.Bounds)
		a := start + float32(side)*(end-start-w)*.5
		if side == 3 {
			a = next
			next += w + gap
		}
		if vertical {
			f.Bounds.Y = a
		} else {
			f.Bounds.X = a
		}
		set[id] = f
	}
	v.commit(v.current.Reframe(set))
}
func (v *screenView) snap(r mathx.Rect, delta mathx.Vec2) mathx.Vec2 {
	snap := func(a, length, d float32, vertical bool, guide *float32) float32 {
		*guide = -1
		raw := a + d
		best := float32(math.Round(float64(raw)/8)*8) - raw
		threshold := 5 / max(.01, v.scale)
		if mathx.Abs(best) > threshold {
			best = threshold + 1
		}
		for i, w := range v.boxes {
			p := v.tpl.Items[i]
			if !w.Visible || v.selectedID(p.Element.ID) {
				continue
			}
			b := w.Bounds
			x, n := (b.X-v.device.X)/v.scale, b.W/v.scale
			if vertical {
				x, n = (b.Y-v.device.Y)/v.scale, b.H/v.scale
			}
			for _, cursor := range [...]float32{raw, raw + length/2, raw + length} {
				for _, edge := range [...]float32{x, x + n/2, x + n} {
					if mathx.Abs(edge-cursor) <= min(threshold, mathx.Abs(best)) {
						*guide, best = edge, edge-cursor
					}
				}
			}
		}
		if mathx.Abs(best) <= threshold {
			return d + best
		}
		return d
	}
	return mathx.Vec2{X: snap(r.X, r.W, delta.X, false, &v.gesture.guideX), Y: snap(r.Y, r.H, delta.Y, true, &v.gesture.guideY)}
}
