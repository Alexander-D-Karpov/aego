package editor

import (
	"fmt"
	"slices"
	"strconv"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/ui/widgets"
)

func variables(doc *aetext.Node) []*aetext.Node {
	values, _ := doc.Field("variables")
	result := make([]*aetext.Node, 0, len(values.List))
	for _, v := range values.List {
		result = append(result, &aetext.Node{Fields: v.Obj})
	}
	return result
}

func stringValue(n *aetext.Node, key string) string {
	val, _ := n.Field(key)
	return val.Str
}

func scalar(c *column, id string, declaration *aetext.Node, val aetext.Value) (aetext.Value, bool, error) {
	ui := c.ui
	widget := ui.ID(id)
	row := c.row()
	switch stringValue(declaration, "type") {
	case "bool":
		flag := val.Bool
		if widgets.ToggleButton(ui, widget, row, strconv.FormatBool(flag), &flag) {
			return aetext.Bool(flag), true, nil
		}
	case "enum":
		members, _ := declaration.Field("members")
		var options []string
		for _, member := range members.List {
			options = append(options, member.Str)
		}
		at := slices.Index(options, val.Str)
		if widgets.Combo(ui, widget, row, &at, options, false) {
			return aetext.String(options[at]), true, nil
		}
	default:
		text := aetext.FormatValue(val)
		if val.Kind == aetext.VString {
			text = val.Str
		}
		if _, ok := widgets.TextFieldRect(ui, widget, row, &text, false); ok {
			if val.Kind == aetext.VString {
				return aetext.String(text), true, nil
			}
			if len(text) > 64 {
				return val, false, fmt.Errorf("invalid number")
			}
			if val.Kind == aetext.VInt {
				i, err := strconv.ParseInt(text, 10, 64)
				return aetext.Int(i), err == nil, err
			}
			f, err := strconv.ParseFloat(text, 32)
			return aetext.Float32(float32(f)), err == nil, err
		}
	}
	return val, false, nil
}

func (v *graphView) initialContext(c *column) {
	p := &v.panel
	s := &p.scenario
	if widgets.Combo(c.ui, c.ui.ID("testPlayer"), c.row(), &s.Player, []string{"P1", "P2", "P3", "P4"}, false) {
		s.Globals = nil
		v.report = nil
		v.preview = nil
	}
	for _, d := range variables(v.parsed) {
		name := stringValue(d, "name")
		target := &s.Globals
		key := name
		switch stringValue(d, "scope") {
		case "parameter":
			target = &s.Parameters
		case "player":
			key = fmt.Sprintf("player.%d.%s", s.Player, name)
		case "global":
		default:
			continue
		}
		val, _ := d.Field("default")
		values := aetext.Node{Fields: *target}
		if override, ok := values.Field(key); ok {
			val = override
		}
		c.title(key)
		if x, ok, err := scalar(c, "initial:"+key, d, val); err != nil {
			v.editErr = err
		} else if ok {
			values.SetField(key, x)
			*target = values.Fields
			v.preview = nil
			v.report = nil
		}
	}
	if len(s.Globals)+len(s.Parameters) > 0 && c.button("defaults", i18n.Tr("editor.dialogue.defaults", "Reset test values")) {
		s.Globals = nil
		s.Parameters = nil
		v.preview = nil
		v.report = nil
	}
}
