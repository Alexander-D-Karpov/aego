package editor

import (
	"aego/engine/i18n"
	"aego/format/aetext"
	"aego/ui/widgets"
	"fmt"
	"slices"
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

func (v *graphView) guardEditor(c *column, n *aetext.Node, key, title string) {
	vars := variables(v.parsed)
	guard, exists := n.Field(key)
	if len(vars) == 0 && !exists {
		return
	}
	ui := c.ui
	ui.PushID(key)
	defer ui.PopID()
	c.title(title)
	data := &aetext.Node{Fields: guard.Obj}
	name := stringValue(data, "var")
	if exists && name == "" {
		c.title(aetext.FormatValue(guard))
		return
	}
	required := key == "if"
	var labels []string
	var choices []*aetext.Node
	if !required {
		choices = append(choices, nil)
		labels = append(labels, i18n.Tr("editor.dialogue.always", "Always"))
	}
	for _, d := range vars {
		labels = append(labels, stringValue(d, "name"))
		choices = append(choices, d)
	}
	idx := 0
	if exists {
		idx = slices.Index(labels, name)
	}
	if widgets.Combo(ui, ui.ID("fact"), c.row(), &idx, labels, false) {
		if choices[idx] == nil {
			if exists {
				v.editErr = v.setGuard(attr(n), key, aetext.Value{}, true)
			}
		} else if labels[idx] != name {
			value, _ := choices[idx].Field("default")
			v.editErr = v.setGuard(attr(n), key, comparison(labels[idx], "eq", value), false)
		}
		return
	}
	if !exists || idx < 0 || choices[idx] == nil {
		return
	}
	source := choices[idx]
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
		v.editErr = v.setGuard(attr(n), key, comparison(name, ops[cur], val), false)
		return
	}
	if val.Kind == aetext.VStruct {
		c.title(aetext.FormatValue(val))
	} else if edited, ok, err := scalar(c, "value", source, val); err != nil {
		v.editErr = err
	} else if ok {
		v.editErr = v.setGuard(attr(n), key, comparison(name, op, edited), false)
	}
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
