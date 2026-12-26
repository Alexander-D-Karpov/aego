package editor

import (
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/ui/widgets"
)

type declarationForm struct {
	name, members         string
	kind, scope, selected int
	show                  bool
}

func declaration(name, kind, scope, members string) aetext.Value {
	d := &aetext.Node{}
	d.SetField("name", aetext.String(strings.TrimSpace(name)))
	d.SetField("type", aetext.String(kind))
	d.SetField("scope", aetext.String(scope))
	init := aetext.String("")
	switch kind {
	case "bool":
		init = aetext.Bool(false)
	case "int":
		init = aetext.Int(0)
	case "float":
		init = aetext.Float32(0)
	case "ref":
		d.SetField("optional", aetext.Bool(true))
	case "enum":
		values := []aetext.Value{}
		for _, v := range strings.Split(members, ",") {
			values = append(values, aetext.String(strings.TrimSpace(v)))
		}
		d.SetField("members", aetext.List(values...))
		init = values[0]
	}
	d.SetField("default", init)
	return aetext.Struct(d.Fields...)
}

func (v *graphView) addVariable(value aetext.Value) error {
	return v.change(func(doc *aetext.Node) error {
		a, _ := doc.Field("variables")
		doc.SetField("variables", aetext.List(append(a.List, value)...))
		return nil
	})
}

func (v *graphView) modifyVariable(at int, init aetext.Value, remove bool) error {
	return v.change(func(doc *aetext.Node) error {
		a, _ := doc.Field("variables")
		if uint(at) >= uint(len(a.List)) {
			return dialogue.ErrStale
		}
		if remove {
			a.List = slices.Delete(a.List, at, at+1)
		} else {
			d := aetext.Node{Fields: a.List[at].Obj}
			d.SetField("default", init)
			a.List[at] = aetext.Struct(d.Fields...)
		}
		doc.SetField("variables", a)
		return nil
	})
}

func (v *graphView) variableForm(c *column) {
	ui := c.ui
	ui.PushID("variables")
	defer ui.PopID()
	f := &v.panel.declarations
	vars := variables(v.parsed)
	if len(vars) > 0 {
		names := make([]string, len(vars))
		for i, d := range vars {
			names[i] = stringValue(d, "name")
		}
		f.selected = min(f.selected, len(vars)-1)
		widgets.Combo(ui, ui.ID("decl"), c.row(), &f.selected, names, false)
		d := vars[f.selected]
		c.title(stringValue(d, "scope") + " · " + stringValue(d, "type"))
		c.title(i18n.Tr("editor.dialogue.initial", "Default value"))
		val, _ := d.Field("default")
		if edited, ok, err := scalar(c, "initial:"+names[f.selected], d, val); err != nil {
			v.editErr = err
		} else if ok {
			v.editErr = v.modifyVariable(f.selected, edited, false)
			return
		}
		if c.button("remove", i18n.Tr("editor.dialogue.remove_variable", "Remove unused variable")) {
			v.editErr = v.modifyVariable(f.selected, aetext.Value{}, true)
			return
		}
	}
	if len(vars) >= dialogue.MaxVariables {
		return
	}
	c.title(i18n.Tr("editor.dialogue.new_variable", "New variable"))
	widgets.TextFieldRect(ui, ui.ID("name"), c.row(), &f.name, true)
	kinds := []string{"bool", "int", "float", "string", "enum", "ref"}
	scopes := []string{"session", "global", "player", "local", "parameter"}
	widgets.Combo(ui, ui.ID("kind"), c.row(), &f.kind, kinds, false)
	widgets.Combo(ui, ui.ID("scope"), c.row(), &f.scope, scopes, false)
	if kinds[f.kind] == "enum" {
		c.title(i18n.Tr("editor.dialogue.enum_list", "Members separated by commas"))
		widgets.TextFieldRect(ui, ui.ID("members"), c.row(), &f.members, true)
	}
	if c.button("add", i18n.Tr("editor.dialogue.add_variable", "Add variable")) {
		v.editErr = v.addVariable(declaration(f.name, kinds[f.kind], scopes[f.scope], f.members))
		if v.editErr == nil {
			f.selected = len(vars)
			f.name = ""
			f.members = ""
		}
	}
}

func destinations(vars []*aetext.Node, kind string) []*aetext.Node {
	var out []*aetext.Node
	for _, d := range vars {
		t := stringValue(d, "type")
		if stringValue(d, "scope") == "parameter" || kind == "add" && t != "int" && t != "float" {
			continue
		}
		out = append(out, d)
	}
	return out
}

func operandDefault(kind string, d *aetext.Node) aetext.Value {
	if kind == "add" {
		if stringValue(d, "type") == "float" {
			return aetext.Float32(1)
		}
		return aetext.Int(1)
	}
	val, _ := d.Field("default")
	return val
}

func compatible(to, from *aetext.Node) bool {
	a, b := stringValue(to, "type"), stringValue(from, "type")
	if a == "float" && b == "int" {
		return true
	}
	if a != b {
		return false
	}
	if a == "enum" {
		x, _ := to.Field("members")
		y, _ := from.Field("members")
		return slices.EqualFunc(x.List, y.List, func(a, b aetext.Value) bool { return a.Str == b.Str })
	}
	if a == "ref" {
		x, _ := to.Field("optional")
		y, _ := from.Field("optional")
		return x.Bool || !y.Bool
	}
	return true
}

func operandField(c *column, d *aetext.Node, vars []*aetext.Node, val aetext.Value) (aetext.Value, bool, error) {
	names := []string{i18n.Tr("editor.dialogue.literal", "Constant")}
	current := 0
	for _, source := range vars {
		if compatible(d, source) {
			name := stringValue(source, "name")
			if val.Kind == aetext.VStruct && val.Obj[0].Value.Str == name {
				current = len(names)
			}
			names = append(names, name)
		}
	}
	if widgets.Combo(c.ui, c.ui.ID("from"), c.row(), &current, names, false) {
		if current > 0 {
			return aetext.Struct(aetext.Field{Name: "from", Value: aetext.String(names[current])}), true, nil
		}
		return operandDefault("set", d), true, nil
	}
	if current > 0 {
		return val, false, nil
	}
	return scalar(c, "literal:"+stringValue(d, "name"), d, val)
}

func (v *graphView) writeEditor(c *column, n *aetext.Node) {
	vars := variables(v.parsed)
	choices := destinations(vars, n.Head)
	labels := make([]string, len(choices))
	for i, d := range choices {
		labels[i] = stringValue(d, "name")
	}
	index := slices.Index(labels, stringValue(n, "var"))
	if index < 0 {
		return
	}
	c.title(i18n.Tr("editor.dialogue.write", "Write to"))
	if widgets.Combo(c.ui, c.ui.ID("destination"), c.row(), &index, labels, false) {
		v.editErr = v.edit(attr(n), func(b *aetext.Node) {
			b.SetField("var", aetext.String(labels[index]))
			b.SetField("value", operandDefault(b.Head, choices[index]))
		})
		return
	}
	d := choices[index]
	val, _ := n.Field("value")
	c.title(fmt.Sprintf("%s · %s", stringValue(d, "scope"), stringValue(d, "type")))
	if edited, ok, err := operandField(c, d, vars, val); err != nil {
		v.editErr = err
	} else if ok {
		v.editErr = v.edit(attr(n), func(b *aetext.Node) { b.SetField("value", edited) })
	}
}
