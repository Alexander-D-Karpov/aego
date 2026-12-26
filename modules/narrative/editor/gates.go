package editor

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (v *graphView) setGuard(id, key string, value aetext.Value, remove bool) error {
	return v.change(func(doc *aetext.Node) error {
		for _, n := range doc.Blocks {
			for _, b := range append([]*aetext.Node{n}, n.Blocks...) {
				if attr(b) != id {
					continue
				}
				if remove {
					b.RemoveField(key)
				} else {
					b.SetField(key, value)
				}
				if key == "enabled" {
					if remove {
						b.RemoveField("reason")
					} else if _, ok := b.Field("reason"); !ok {
						b.SetField("reason", aetext.String("dialogue.locked"))
					}
				}
				return nil
			}
		}
		return fmt.Errorf("missing guard target %q", id)
	})
}

func comparison(property string, op string, value aetext.Value) aetext.Value {
	return aetext.Struct(
		aetext.Field{Name: "var", Value: aetext.String(property)},
		aetext.Field{Name: "op", Value: aetext.String(op)},
		aetext.Field{Name: "value", Value: value})
}

func predicate(op string, value aetext.Value) aetext.Value {
	return aetext.Struct(aetext.Field{Name: op, Value: value})
}

func firstTest(vars []*aetext.Node, id string) aetext.Value {
	if len(vars) == 0 {
		return predicate("visited", aetext.String(id))
	}
	d := vars[0]
	value, _ := d.Field("default")
	return comparison(stringValue(d, "name"), "eq", value)
}

func testKind(value aetext.Value) string {
	if value.Kind == aetext.VInvalid {
		return ""
	}
	if len(value.Obj) == 1 {
		return value.Obj[0].Name
	}
	return "var"
}

// Keep the previous expression when grouping tests. Nothing in the parsed document is mutated.
func changeKind(value aetext.Value, kind string, vars []*aetext.Node, id string) aetext.Value {
	old := testKind(value)
	if old == kind {
		return value
	}
	if old == "" {
		value = firstTest(vars, id)
	}
	switch kind {
	case "var":
		return firstTest(vars, id)
	case "visited":
		return predicate(kind, aetext.String(id))
	case "not":
		return predicate(kind, value)
	case "all", "any":
		if old == "all" || old == "any" {
			return predicate(kind, value.Obj[0].Value)
		}
		return predicate(kind, aetext.List(value))
	}
	return aetext.Value{}
}

func (v *graphView) guardEditor(c *column, n *aetext.Node, key, title string) {
	guard, _ := n.Field(key)
	c.ui.PushID(key)
	defer c.ui.PopID()
	c.title(title)
	if next, ok := v.testEditor(c, variables(v.parsed), guard, key != "if"); ok {
		v.editErr = v.setGuard(attr(n), key, next, next.Kind == aetext.VInvalid)
	}
}

func (v *graphView) testEditor(c *column, vars []*aetext.Node, value aetext.Value, optional bool) (aetext.Value, bool) {
	ui := c.ui
	kind := testKind(value)
	var kinds, labels []string
	option := func(k, title string) { kinds = append(kinds, k); labels = append(labels, title) }
	if optional {
		option("", i18n.Tr("editor.dialogue.always", "Always"))
	}
	if len(vars) > 0 {
		option("var", i18n.Tr("editor.dialogue.compare", "Compare a variable"))
	}
	option("visited", i18n.Tr("editor.dialogue.visited_node", "Visited node"))
	option("all", i18n.Tr("editor.dialogue.all_of", "All conditions"))
	option("any", i18n.Tr("editor.dialogue.any_of", "Any condition"))
	option("not", i18n.Tr("editor.dialogue.negate", "Not"))
	index := slices.Index(kinds, kind)
	first := v.cards[0].id
	if widgets.Combo(ui, ui.ID("testKind"), c.row(), &index, labels, false) && kinds[index] != kind {
		return changeKind(value, kinds[index], vars, first), true
	}
	switch kind {
	case "var":
		return v.comparisonEditor(c, vars, value)
	case "visited":
		nodes := make([]string, len(v.cards))
		for i, card := range v.cards {
			nodes[i] = card.id
		}
		pos := slices.Index(nodes, value.Obj[0].Value.Str)
		if widgets.Combo(ui, ui.ID("visited"), c.row(), &pos, nodes, false) {
			return predicate(kind, aetext.String(nodes[pos])), true
		}
	case "all", "any", "not":
		indent := min(float32(10), max(0, c.r.W-128))
		c.r.X += indent
		c.r.W -= indent
		defer func() { c.r.X -= indent; c.r.W += indent }()
		sub := value.Obj[0].Value
		ui.PushID(kind)
		defer ui.PopID()
		if kind == "not" {
			if c.button("unwrap", i18n.Tr("editor.dialogue.unwrap", "Remove negation")) {
				return sub, true
			}
			next, ok := v.testEditor(c, vars, sub, false)
			if ok {
				return predicate("not", next), true
			}
			return value, false
		}
		terms := sub.List
		for i, term := range terms {
			ui.PushIDInt(i)
			a, b := halves(c.row())
			ui.TextIn(a, fmt.Sprintf("%d / %d", i+1, len(terms)), ui.Theme.TextDim, core.AlignLeft)
			if len(terms) > 1 && widgets.ButtonRect(ui, ui.ID("remove"), b, i18n.Tr("editor.dialogue.remove_test", "Remove")) {
				ui.PopID()
				return predicate(kind, aetext.List(slices.Delete(slices.Clone(terms), i, i+1)...)), true
			}
			next, ok := v.testEditor(c, vars, term, false)
			ui.PopID()
			if ok {
				edited := slices.Clone(terms)
				edited[i] = next
				return predicate(kind, aetext.List(edited...)), true
			}
		}
		if len(terms) < 64 && c.button("plus", i18n.Tr("editor.dialogue.add_test", "Add condition")) {
			return predicate(kind, aetext.List(append(slices.Clip(terms), firstTest(vars, first))...)), true
		}
		if len(terms) == 1 && c.button("ungroup", i18n.Tr("editor.dialogue.ungroup", "Ungroup")) {
			return terms[0], true
		}
	}
	return value, false
}

func (v *graphView) comparisonEditor(c *column, vars []*aetext.Node, guard aetext.Value) (aetext.Value, bool) {
	ui := c.ui
	data := &aetext.Node{Fields: guard.Obj}
	name := stringValue(data, "var")
	labels := make([]string, len(vars))
	for i, d := range vars {
		labels[i] = stringValue(d, "name")
	}
	idx := slices.Index(labels, name)
	if widgets.Combo(ui, ui.ID("fact"), c.row(), &idx, labels, false) && labels[idx] != name {
		return firstTest(vars[idx:], ""), true
	}
	if idx < 0 {
		return guard, false
	}
	source := vars[idx]
	ops := []string{"eq", "ne"}
	symbols := []string{"=", "≠"}
	typ := stringValue(source, "type")
	if typ == "int" || typ == "float" {
		ops = append(ops, "lt", "le", "gt", "ge")
		symbols = append(symbols, "<", "≤", ">", "≥")
	}
	val, _ := data.Field("value")
	op := stringValue(data, "op")
	cur := slices.Index(ops, op)
	if widgets.Combo(ui, ui.ID("op"), c.row(), &cur, symbols, false) {
		return comparison(name, ops[cur], val), true
	}
	if edited, ok, err := operandField(c, source, vars, val); err != nil {
		v.editErr = err
	} else if ok {
		return comparison(name, op, edited), true
	}
	return guard, false
}

func (v *graphView) addOption(id string) error {
	return v.edit(id, func(n *aetext.Node) {
		target, _ := n.Field("fallback")
		fallback := &aetext.Node{Fields: target.Obj}
		o := &aetext.Node{Head: "option", Attrs: identity(fresh())}
		o.SetField("text", aetext.String("dialogue.new"))
		o.SetField("next", route(fresh(), stringValue(fallback, "to")))
		n.Blocks = append(n.Blocks, o)
	})
}
