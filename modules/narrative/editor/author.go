package editor

import (
	"errors"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
)

type port struct {
	owner, edge, to, name string
}

func attr(n *aetext.Node) string { x, _ := n.Attr("id"); return x.Str }
func fresh() string              { return ids.NewNodeID().String() }
func identity(id string) []aetext.Field {
	return []aetext.Field{{Name: "id", Value: aetext.String(id)}}
}
func route(id, to string) aetext.Value {
	return aetext.Struct(aetext.Field{Name: "id", Value: aetext.String(id)}, aetext.Field{Name: "to", Value: aetext.String(to)})
}
func place(n *aetext.Node, p mathx.Vec2) {
	n.SetField("position", aetext.List(aetext.Float32(p.X), aetext.Float32(p.Y)))
}
func ports(n *aetext.Node, visit func(*aetext.Node, port)) {
	scan := func(node *aetext.Node) {
		for _, field := range node.Fields {
			switch field.Name {
			case "next", "failed", "otherwise", "fallback", "default", "timeout":
				e := aetext.Node{Fields: field.Value.Obj}
				id, _ := e.Field("id")
				to, _ := e.Field("to")
				visit(node, port{attr(n), id.Str, to.Str, field.Name})
			}
		}
	}
	scan(n)
	for _, child := range n.Blocks {
		scan(child)
	}
}

func (v *graphView) change(apply func(*aetext.Node) error) error {
	if v.parsed == nil || !v.doc.Binding.PreviewCurrent(v.rev) {
		return errors.New("dialogue: stale document")
	}
	next := v.parsed.Clone()
	if err := apply(next); err != nil {
		return err
	}
	return v.doc.Binding.ApplySource(v.rev, aetext.Write(next))
}

func (v *graphView) selectedIDs() []string {
	var ids []string
	for i := range v.cards {
		id := v.cards[i].id
		if v.isSelected(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (v *graphView) isSelected(id string) bool { return id == v.selected || v.group[id] }

func (v *graphView) selectCard(id string, extend bool) {
	if extend {
		if v.group == nil {
			v.group = map[string]bool{}
		}
		v.group[v.selected] = true
		v.group[id] = true
	} else {
		v.group = nil
	}
	v.selected = id
	v.out = 0
}

func (v *graphView) arrange(delta mathx.Vec2, mode string) error {
	p := v.cards[v.index[v.selected]].pos
	return v.change(func(doc *aetext.Node) error {
		for i, id := range v.selectedIDs() {
			j := v.index[id]
			pos := v.cards[j].pos
			switch mode {
			case "row":
				pos.Y = p.Y
			case "column":
				pos.X = p.X
			case "grid":
				pos = p.Add(mathx.V2(float32(i%3)*240, float32(i/3)*220))
			case "move":
				pos = pos.Add(delta)
			default:
				return errors.New("unknown arrangement")
			}
			place(doc.Blocks[j], pos)
		}
		return nil
	})
}

func (v *graphView) redirect(p port, target string) error {
	index, ok := v.index[p.owner]
	if !ok {
		return errors.New("missing source")
	}
	return v.change(func(doc *aetext.Node) error {
		found := false
		ports(doc.Blocks[index], func(n *aetext.Node, current port) {
			if current == p {
				n.SetField(p.name, route(p.edge, target))
				found = true
			}
		})
		if !found {
			return fmt.Errorf("missing edge %q", p.edge)
		}
		return nil
	})
}

func (v *graphView) insert(p port, kind, key string) error {
	j, ok := v.index[p.owner]
	if !ok {
		return errors.New("missing source")
	}
	id := fresh()
	n := &aetext.Node{Head: kind, Attrs: identity(id)}
	pos := v.cards[j].pos.Add(mathx.V2(212, 0))
	place(n, pos)
	var extra []*aetext.Node
	switch kind {
	case "line":
		n.SetField("text", aetext.String(key))
	case "action":
		n.SetField("command", aetext.String(key))
		n.SetField("failed", route(fresh(), p.to))
	case "set", "add":
		vars := destinations(variables(v.parsed), kind)
		if len(vars) == 0 {
			return errors.New("no writable variable of the required type")
		}
		n.SetField("var", aetext.String(stringValue(vars[0], "name")))
		n.SetField("value", operandDefault(kind, vars[0]))
	case "wait":
		n.SetField("ticks", aetext.Int(60))
	case "switch":
		vars := variables(v.parsed)
		if len(vars) == 0 {
			return errors.New("switch requires a variable")
		}
		n.SetField("var", aetext.String(stringValue(vars[0], "name")))
		n.SetField("default", route(fresh(), p.to))
		n.Blocks = []*aetext.Node{caseNode(operandDefault("set", vars[0]), p.to)}
	case "call":
		entry, ret := fresh(), fresh()
		n.SetField("entry", aetext.String(entry))
		begin := &aetext.Node{Head: "entry", Attrs: identity(entry)}
		begin.SetField("name", aetext.String("call_"+entry[:8]))
		begin.SetField("next", route(fresh(), ret))
		stop := &aetext.Node{Head: "return", Attrs: identity(ret)}
		y := pos.Y + 220
		for _, card := range v.cards {
			y = max(y, card.pos.Y+card.height()+80)
		}
		place(begin, mathx.V2(pos.X, y))
		place(stop, mathx.V2(pos.X+226, y))
		extra = []*aetext.Node{begin, stop}
	case "choice":
		n.SetField("fallback", route(fresh(), p.to))
		for _, suffix := range []string{".yes", ".no"} {
			o := &aetext.Node{Head: "option", Attrs: identity(fresh())}
			o.SetField("text", aetext.String(key+suffix))
			o.SetField("next", route(fresh(), p.to))
			n.Blocks = append(n.Blocks, o)
		}
	case "end":
		n.SetField("result", aetext.String(key))
	case "branch":
		n.SetField("if", firstTest(variables(v.parsed), p.owner))
		n.SetField("otherwise", route(fresh(), p.to))
	case "jump":
	default:
		return fmt.Errorf("unknown node %q", kind)
	}
	if kind != "end" && kind != "choice" && kind != "switch" {
		n.SetField("next", route(fresh(), p.to))
	}
	if err := v.change(func(doc *aetext.Node) error {
		found := false
		ports(doc.Blocks[j], func(b *aetext.Node, current port) {
			if current == p {
				b.SetField(p.name, route(p.edge, id))
				found = true
			}
		})
		if !found {
			return fmt.Errorf("missing edge %q", p.edge)
		}
		for i := range v.cards {
			c := &v.cards[i]
			if c.pos.X >= pos.X-30 && c.pos.Y > pos.Y-180 && c.pos.Y < pos.Y+180 {
				place(doc.Blocks[i], c.pos.Add(mathx.V2(226, 0)))
			}
		}
		doc.Blocks = append(doc.Blocks, n)
		doc.Blocks = append(doc.Blocks, extra...)
		return nil
	}); err != nil {
		return err
	}
	v.selectCard(id, false)
	return nil
}

func (v *graphView) moveOption(id string, from, to int) error {
	n, ok := v.index[id]
	if !ok || v.cards[n].kind != "choice" || uint(from) >= uint(len(v.parsed.Blocks[n].Blocks)) || uint(to) >= uint(len(v.parsed.Blocks[n].Blocks)) {
		return errors.New("invalid answer index")
	}
	return v.edit(id, func(b *aetext.Node) {
		o := b.Blocks[from]
		b.Blocks = slices.Delete(b.Blocks, from, from+1)
		b.Blocks = slices.Insert(b.Blocks, to, o)
	})
}

type clipboard struct {
	asset ids.AssetID
	nodes []*aetext.Node
	roles []aetext.Value
}

func (v *graphView) copySelection() clipboard {
	clip := clipboard{asset: v.doc.Asset}
	for _, id := range v.selectedIDs() {
		j := v.index[id]
		n := v.parsed.Blocks[j].Clone()
		place(n, v.cards[j].pos)
		clip.nodes = append(clip.nodes, n)
	}
	cast, _ := v.parsed.Field("speakers")
	for _, role := range cast.List {
		id := stringValue(&aetext.Node{Fields: role.Obj}, "id")
		for _, n := range clip.nodes {
			if (n.Head == "line" || n.Head == "choice") && stringValue(n, "speaker") == id {
				clip.roles = append(clip.roles, role.Clone())
				break
			}
		}
	}
	return clip
}

// Only structural references follow a copied node. Text keys and command arguments retain shared identity.
func remapTests(value *aetext.Value, names map[string]string, crossDocument bool) error {
	for i := range value.List {
		if err := remapTests(&value.List[i], names, crossDocument); err != nil {
			return err
		}
	}
	for i := range value.Obj {
		f := &value.Obj[i]
		switch f.Name {
		case "visited":
			if target, ok := names[f.Value.Str]; ok {
				f.Value = aetext.String(target)
			} else if crossDocument {
				return fmt.Errorf("include visited node %q in the selection", f.Value.Str)
			}
		case "all", "any", "not":
			if err := remapTests(&f.Value, names, crossDocument); err != nil {
				return err
			}
		}
	}
	return nil
}

func (v *graphView) paste(clip clipboard, external string) (map[string]string, error) {
	if len(clip.nodes) == 0 || len(clip.nodes)+len(v.cards) > dialogue.MaxNodes {
		return nil, errors.New("invalid selection size")
	}
	names := map[string]string{}
	for _, n := range clip.nodes {
		names[attr(n)] = fresh()
	}
	err := v.change(func(doc *aetext.Node) error {
		if clip.asset != v.doc.Asset {
			if err := mergeRoles(doc, clip.roles); err != nil {
				return err
			}
		}
		for _, source := range clip.nodes {
			n := source.Clone()
			id := names[attr(n)]
			n.Attrs = identity(id)
			if n.Head == "entry" {
				n.SetField("name", aetext.String("entry_"+id))
			}
			if n.Head == "call" {
				entry, _ := n.Field("entry")
				if dest, ok := names[entry.Str]; ok {
					n.SetField("entry", aetext.String(dest))
				} else if clip.asset != v.doc.Asset {
					return fmt.Errorf("include called entry %q in the selection", entry.Str)
				}
			}
			p, _ := n.Field("position")
			place(n, mathx.V2(float32(p.List[0].AsFloat())+36, float32(p.List[1].AsFloat())+180))
			var issue error
			ports(n, func(b *aetext.Node, p port) {
				dest, ok := names[p.to]
				if !ok {
					dest = p.to
					if clip.asset != v.doc.Asset {
						index, exists := v.index[external]
						if !exists || v.cards[index].kind == "entry" {
							issue = fmt.Errorf("choose a destination for edge %q", p.edge)
							return
						}
						dest = external
					}
				}
				b.SetField(p.name, route(fresh(), dest))
			})
			if issue != nil {
				return issue
			}
			for _, child := range n.Blocks {
				if child.Head == "option" {
					child.Attrs = identity(fresh())
				}
			}
			for _, b := range append([]*aetext.Node{n}, n.Blocks...) {
				for i := range b.Fields {
					field := &b.Fields[i]
					switch field.Name {
					case "enabled", "visible", "if":
						if err := remapTests(&field.Value, names, clip.asset != v.doc.Asset); err != nil {
							return err
						}
					}
				}
			}
			doc.Blocks = append(doc.Blocks, n)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	v.group = make(map[string]bool)
	for _, id := range names {
		v.group[id] = true
	}
	v.selected = names[attr(clip.nodes[0])]
	v.out = 0
	return names, nil
}
