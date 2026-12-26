package uidoc

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
)

func (d *Document) Parent(id ElementID) (ElementID, int) {
	for i := range d.Elements {
		if j := slices.Index(d.Elements[i].Children, id); j >= 0 {
			return d.Elements[i].ID, j
		}
	}
	return ElementID{}, -1
}

func nums(ns ...float32) aetext.Value {
	vals := make([]aetext.Value, len(ns))
	for i, n := range ns {
		vals[i] = aetext.Float32(n)
	}
	return aetext.List(vals...)
}

func (d *Document) Insert(parent ElementID, position int, kind string, rect mathx.Rect, init func(*aetext.Node)) (*Document, ElementID, error) {
	return d.InsertWithID(ids.NewNodeID(), parent, position, kind, rect, init)
}

// InsertWithID keeps the same element identity through dry-run, approval and history.
func (d *Document) InsertWithID(id, parent ElementID, position int, kind string, rect mathx.Rect, init func(*aetext.Node)) (*Document, ElementID, error) {
	if _, ok := d.Lookup(id); id.IsZero() || ok {
		return nil, ElementID{}, fmt.Errorf("empty or duplicate element ID %s", id)
	}
	if _, ok := Describe(kind); !ok {
		return nil, ElementID{}, fmt.Errorf("unknown control %q", kind)
	}
	n := d.Source()
	if err := d.attach(n, parent, id, position); err != nil {
		return nil, ElementID{}, err
	}
	b := &aetext.Node{Head: kind, Label: kind, Attrs: []aetext.Field{{Name: "version", Value: aetext.Int(1)}, {Name: "id", Value: aetext.NodeRef(id.String())}}}
	b.SetField("rect", nums(rect.X, rect.Y, rect.W, rect.H))
	switch kind {
	case "button", "label", "checkbox", "toggle", "notice", "hint":
		b.SetField("text", aetext.String(kind))
	case "radio":
		b.SetField("group", aetext.String("choice"))
		b.SetField("key", aetext.String(id.Short()))
		b.SetField("text", aetext.String(kind))
	case "slider", "progress":
		b.SetField("value", aetext.Float32(.6))
	case "dropdown", "tabs", "list":
		var options []aetext.Value
		for _, label := range []string{"A", "B"} {
			options = append(options, aetext.Value{Kind: aetext.VStruct, Obj: []aetext.Field{{Name: "id", Value: aetext.String(label)}, {Name: "label", Value: aetext.String(label)}}})
		}
		b.SetField("options", aetext.List(options...))
	case "panel", "dialog", "popup", "scroll":
		b.SetField("fill", aetext.Color(0x20354bff))
	case "textInput":
		b.SetField("placeholder", aetext.String("Text"))
	}
	if init != nil {
		init(b)
	}
	n.Blocks = append(n.Blocks, b)
	next, err := edited(n)
	if err != nil {
		return nil, ElementID{}, err
	}
	return next, id, nil
}

// ChangeMany validates once so crossed references may be changed together.
func (d *Document) ChangeMany(ids []ElementID, edit func(Element, *aetext.Node) error) (*Document, error) {
	n := d.Source()
	seen := map[ElementID]bool{}
	for _, id := range ids {
		i, ok := d.index[id]
		if !ok || seen[id] {
			return nil, fmt.Errorf("missing or duplicate selection %s", id)
		}
		seen[id] = true
		if err := edit(d.Elements[i], n.Blocks[i]); err != nil {
			return nil, err
		}
	}
	return edited(n)
}

type FrameEdit struct {
	Parent, Bounds              mathx.Rect
	AnchorMin, AnchorMax, Pivot mathx.Vec2
	Reanchor                    bool
	Resize                      bool
}

// Reframe inverts the free-layout equations in logical units. Parent excludes padding.
func (d *Document) Reframe(frames map[ElementID]FrameEdit) (*Document, error) {
	ids := make([]ElementID, 0, len(frames))
	for i := range d.Elements {
		if _, ok := frames[d.Elements[i].ID]; ok {
			ids = append(ids, d.Elements[i].ID)
		}
	}
	if len(ids) != len(frames) {
		return nil, fmt.Errorf("selection no longer present")
	}
	return d.ChangeMany(ids, func(e Element, n *aetext.Node) error {
		parent, _ := d.Parent(e.ID)
		p, ok := d.Lookup(parent)
		if !ok || p.Layout.Managed() {
			return fmt.Errorf("%s is positioned by its parent", e.Name)
		}
		f := frames[e.ID]
		l := e.Layout
		if f.Reanchor {
			l.AnchorMin, l.AnchorMax, l.Pivot = f.AnchorMin, f.AnchorMax, f.Pivot
			n.SetField("anchors", nums(l.AnchorMin.X, l.AnchorMin.Y, l.AnchorMax.X, l.AnchorMax.Y))
			n.SetField("pivot", nums(l.Pivot.X, l.Pivot.Y))
		}
		inner := l.Margin.inset(f.Parent)
		r := f.Bounds
		if r.W < 0 || r.H < 0 {
			return fmt.Errorf("negative size")
		}
		axis := func(start, span, lo, hi, pivot, at, width float32) (float32, float32) {
			extra := width - (hi-lo)*span
			a := at - start - lo*span + pivot*extra
			if hi > lo {
				return a, a + extra
			}
			return a, 0
		}
		x, right := axis(inner.X, inner.W, l.AnchorMin.X, l.AnchorMax.X, l.Pivot.X, r.X, r.W)
		y, bottom := axis(inner.Y, inner.H, l.AnchorMin.Y, l.AnchorMax.Y, l.Pivot.Y, r.Y, r.H)
		width, height := e.Bounds.W, e.Bounds.H
		if f.Resize || f.Reanchor {
			width, height = r.W, r.H
			if f.Resize {
				n.RemoveField("preferred")
				n.RemoveField("percent")
				n.RemoveField("width")
				n.RemoveField("height")
			}
		}
		if l.Anchored || f.Reanchor {
			n.SetField("offsets", nums(x, y, right, bottom))
			x, y = 0, 0
		} else {
			n.RemoveField("offsets")
		}
		n.SetField("rect", nums(x, y, width, height))
		return nil
	})
}
func (l Layout) Managed() bool {
	return l.Flow == "row" || l.Flow == "column" || l.Flow == "grid" || l.Flow == "overlay"
}
func (l Layout) Interior(r mathx.Rect) mathx.Rect { return l.Padding.inset(r) }

func (d *Document) selection(ids []ElementID) ([]ElementID, map[ElementID]bool, error) {
	wanted := map[ElementID]bool{}
	for _, id := range ids {
		if _, ok := d.index[id]; !ok {
			return nil, nil, fmt.Errorf("missing element %s", id)
		}
		wanted[id] = true
	}
	if len(wanted) == 0 {
		return nil, nil, fmt.Errorf("empty selection")
	}
	var roots []ElementID
	set := map[ElementID]bool{}
	var visit func(ElementID, bool)
	visit = func(id ElementID, ancestor bool) {
		if !ancestor && wanted[id] {
			roots = append(roots, id)
			ancestor = true
		}
		if ancestor {
			set[id] = true
		}
		for _, child := range d.Elements[d.index[id]].Children {
			visit(child, ancestor)
		}
	}
	visit(d.Root, false)
	return roots, set, nil
}

func (d *Document) DeleteMany(ids []ElementID) (*Document, error) {
	_, set, err := d.selection(ids)
	if err != nil {
		return nil, err
	}
	if set[d.Root] {
		return nil, fmt.Errorf("cannot remove the root")
	}
	if err = d.conflicts(set, true, false); err != nil {
		return nil, err
	}
	n := d.Source()
	keep := n.Blocks[:0]
	for i, b := range n.Blocks {
		if set[d.Elements[i].ID] {
			continue
		}
		if v, ok := b.Field("children"); ok {
			v.List = slices.DeleteFunc(v.List, func(x aetext.Value) bool { id, _ := reference(x); return set[id] })
			b.SetField("children", v)
		}
		keep = append(keep, b)
	}
	n.Blocks = keep
	return edited(n)
}

// SetRule updates one selector in this sheet without flattening the inherited theme.
func (d *Document) SetRule(kind, variant, state, field string, x aetext.Value) (*Document, error) {
	if Properties[field] == 0 {
		return nil, fmt.Errorf("unknown style property %s", field)
	}
	n := d.Source()
	entries, _ := n.Field("styles")
	match := -1
	for i, item := range entries.List {
		var k, v, s string
		for _, f := range item.Obj {
			switch f.Name {
			case "kind":
				k = f.Value.Ident
			case "variant":
				v = f.Value.Str
			case "state":
				s = f.Value.Ident
			}
		}
		if k == kind && v == variant && s == state {
			match = i
			break
		}
	}
	if match < 0 {
		if x.Kind == aetext.VInvalid {
			return d, nil
		}
		match = len(entries.List)
		fs := []aetext.Field{{Name: "kind", Value: aetext.Ident(kind)}}
		if variant != "" {
			fs = append(fs, aetext.Field{Name: "variant", Value: aetext.String(variant)})
		}
		if state != "" {
			fs = append(fs, aetext.Field{Name: "state", Value: aetext.Ident(state)})
		}
		entries.List = append(entries.List, aetext.Struct(fs...))
	}
	item := aetext.Node{Fields: entries.List[match].Obj}
	if x.Kind == aetext.VInvalid {
		item.RemoveField(field)
	} else {
		item.SetField(field, x)
	}
	entries.List[match].Obj = item.Fields
	n.SetField("styles", aetext.List(entries.List...))
	return edited(n)
}

// SetBinding edits one projection and leaves the other records intact.
func (d *Document) SetBinding(id ElementID, i int, b *Binding) (*Document, error) {
	e, ok := d.Lookup(id)
	if !ok || i < 0 || i > len(e.Bindings) || i == len(e.Bindings) && b == nil {
		return nil, fmt.Errorf("invalid binding index %d", i)
	}
	return d.Change(id, func(n *aetext.Node) {
		list, _ := n.Field("bindings")
		if b == nil {
			list.List = append(list.List[:i], list.List[i+1:]...)
		} else {
			record := &aetext.Node{}
			for _, pair := range [][2]string{{"source", b.Source}, {"path", b.Path}, {"target", b.Target}, {"mode", b.Mode}, {"transform", b.Transform}, {"format", b.Format}, {"round", b.Round}} {
				if pair[1] != "" {
					record.SetField(pair[0], aetext.String(pair[1]))
				}
			}
			if b.Optional {
				record.SetField("optional", aetext.Bool(true))
			}
			if b.Fallback.Kind != aetext.VInvalid {
				record.SetField("fallback", b.Fallback.Clone())
			}
			if i == len(list.List) {
				list.List = append(list.List, aetext.Value{})
			}
			list.List[i] = aetext.Struct(record.Fields...)
		}
		if len(list.List) == 0 {
			n.RemoveField("bindings")
		} else {
			n.SetField("bindings", aetext.List(list.List...))
		}
	})
}
