package uidoc

import (
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
)

// Change returns a validated replacement. The caller commits its canonical text as one history step.
func (d *Document) Change(id ElementID, edit func(*aetext.Node)) (*Document, error) {
	i, ok := d.index[id]
	if !ok {
		return nil, fmt.Errorf("no element %s", id)
	}
	n := d.Source()
	edit(n.Blocks[i])
	return edited(n)
}

func edited(n *aetext.Node) (*Document, error) {
	return Parse(aetext.Write(n), "screen")
}

// visitRefs includes extension properties and nested lists that use the node reference type.
func visitRefs(n *aetext.Node, fn func(string, *aetext.Value, ElementID)) {
	var walk func(string, *aetext.Value)
	walk = func(path string, v *aetext.Value) {
		switch v.Kind {
		case aetext.VNode:
			if id, err := reference(*v); err == nil {
				fn(path, v, id)
			}
		case aetext.VList:
			for i := range v.List {
				walk(path, &v.List[i])
			}
		case aetext.VStruct:
			for i := range v.Obj {
				f := &v.Obj[i]
				walk(path+"."+f.Name, &f.Value)
			}
		}
	}
	for _, fs := range [][]aetext.Field{n.Attrs, n.Fields} {
		for i := range fs {
			walk(fs[i].Name, &fs[i].Value)
		}
	}
}

func (d *Document) conflicts(set map[ElementID]bool, incoming, outgoing bool) error {
	var conflicts []string
	for i, e := range d.Elements {
		inside := set[e.ID]
		if inside && !outgoing || !inside && !incoming {
			continue
		}
		visitRefs(d.source.Blocks[i], func(field string, _ *aetext.Value, to ElementID) {
			if field != "children" && set[to] != inside {
				conflicts = append(conflicts, fmt.Sprintf("%s.%s -> %s", e.ID, field, to))
			}
		})
	}
	if len(conflicts) != 0 {
		return fmt.Errorf("references cross the selected subtree: %s", strings.Join(conflicts, ", "))
	}
	return nil
}

func (d *Document) detach(n *aetext.Node, id ElementID) error {
	if d.Root == id {
		return fmt.Errorf("cannot remove the root %s", id)
	}
	for i, e := range d.Elements {
		if j := slices.Index(e.Children, id); j >= 0 {
			parent := n.Blocks[i]
			v, _ := parent.Field("children")
			v.List = slices.Delete(v.List, j, j+1)
			parent.SetField("children", v)
			return nil
		}
	}
	return fmt.Errorf("missing parent for %s", id)
}

func (d *Document) attach(n *aetext.Node, parent, id ElementID, position int) error {
	i, ok := d.index[parent]
	if !ok {
		return fmt.Errorf("missing destination %s", parent)
	}
	b := n.Blocks[i]
	v, _ := b.Field("children")
	if position < 0 || position > len(v.List) {
		return fmt.Errorf("child index %d is out of range", position)
	}
	b.SetField("children", aetext.List(slices.Insert(v.List, position, aetext.NodeRef(id.String()))...))
	return nil
}

func (d *Document) Move(id, parent ElementID, position int) (*Document, error) {
	n := d.Source()
	if err := d.detach(n, id); err != nil {
		return nil, err
	}
	if err := d.attach(n, parent, id, position); err != nil {
		return nil, err
	}
	return edited(n)
}

func (d *Document) Delete(id ElementID) (*Document, error) {
	return d.DeleteMany([]ElementID{id})
}

// CopyTo remaps references inside the branch. A different destination cannot inherit local links.
func (d *Document) CopyTo(id ElementID, dst *Document, parent ElementID, position int) (*Document, map[ElementID]ElementID, error) {
	return d.CopyManyTo([]ElementID{id}, dst, parent, position)
}

func (d *Document) CopyManyTo(keys []ElementID, dst *Document, parent ElementID, position int) (*Document, map[ElementID]ElementID, error) {
	roots, set, err := d.selection(keys)
	if err != nil {
		return nil, nil, err
	}
	if len(set)+len(dst.Elements) > MaxElements {
		return nil, nil, fmt.Errorf("copy exceeds %d elements", MaxElements)
	}
	if d != dst {
		if err = d.conflicts(set, false, true); err != nil {
			return nil, nil, err
		}
	}
	m := make(map[ElementID]ElementID, len(set))
	for old := range set {
		m[old] = ids.NewNodeID()
	}
	n := dst.Source()
	for j, id := range roots {
		if err = dst.attach(n, parent, m[id], position+j); err != nil {
			return nil, nil, err
		}
	}
	for i, e := range d.Elements {
		if !set[e.ID] {
			continue
		}
		b := d.source.Blocks[i].Clone()
		visitRefs(b, func(_ string, v *aetext.Value, old ElementID) {
			if k, ok := m[old]; ok {
				v.Str = k.String()
			}
		})
		n.Blocks = append(n.Blocks, b)
	}
	next, err := edited(n)
	if err != nil {
		return nil, nil, err
	}
	return next, m, nil
}

// ResetStyle removes one local override without copying the value from the theme.
func (d *Document) ResetStyle(id ElementID, name string) (*Document, error) {
	if Properties[name] == 0 {
		return nil, fmt.Errorf("unknown style property %q", name)
	}
	return d.Change(id, func(n *aetext.Node) { n.RemoveField(name) })
}

// Instantiate copies a document template into an independent set of stable element identities.
func (d *Document) Instantiate() (*Document, error) {
	n := d.Source()
	table := make(map[ElementID]ElementID, len(d.Elements))
	for _, e := range d.Elements {
		table[e.ID] = ids.NewNodeID()
	}
	replace := func(_ string, v *aetext.Value, id ElementID) {
		if next, ok := table[id]; ok {
			v.Str = next.String()
		}
	}
	visitRefs(n, replace)
	for _, x := range n.Blocks {
		visitRefs(x, replace)
	}
	return edited(n)
}
