package editor

import (
	"fmt"
	"slices"
	"strconv"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/ui/widgets"
)

func caseNode(value aetext.Value, to string) *aetext.Node {
	b := &aetext.Node{Head: "case"}
	b.SetField("value", value)
	b.SetField("next", route(fresh(), to))
	return b
}

func edgeTarget(n *aetext.Node, name string) string {
	out, _ := n.Field(name)
	return stringValue(&aetext.Node{Fields: out.Obj}, "to")
}

func caseLiteral(d, n *aetext.Node) (aetext.Value, bool) {
	members, _ := d.Field("members")
	test := func(x aetext.Value) bool {
		for _, arm := range n.Blocks {
			old, _ := arm.Field("value")
			if (x.Kind == aetext.VFloat && x.AsFloat() == old.AsFloat()) || aetext.FormatValue(old) == aetext.FormatValue(x) {
				return false
			}
		}
		return true
	}
	for i := 0; i <= len(n.Blocks); i++ {
		var next aetext.Value
		switch stringValue(d, "type") {
		case "enum":
			if i >= len(members.List) {
				return next, false
			}
			next = members.List[i]
		case "bool":
			if i > 1 {
				return next, false
			}
			next = aetext.Bool(i > 0)
		case "int":
			next = aetext.Int(int64(i))
		case "float":
			next = aetext.Float32(float32(i))
		case "string":
			next = aetext.String("case_" + strconv.Itoa(i))
		default:
			return next, false
		}
		if test(next) {
			return next, true
		}
	}
	return aetext.Value{}, false
}

func (v *graphView) switchPanel(c *column, n *aetext.Node) {
	vars := variables(v.parsed)
	labels := make([]string, len(vars))
	for i, d := range vars {
		labels[i] = stringValue(d, "name")
	}
	selected := slices.Index(labels, stringValue(n, "var"))
	if selected < 0 {
		return
	}
	if widgets.Combo(c.ui, c.ui.ID("switchVar"), c.row(), &selected, labels, false) {
		v.editErr = v.edit(attr(n), func(b *aetext.Node) {
			b.SetField("var", aetext.String(labels[selected]))
			for i, arm := range b.Blocks {
				value := operandDefault("set", vars[selected])
				if i > 0 {
					if x, ok := caseLiteral(vars[selected], &aetext.Node{Blocks: b.Blocks[:i]}); ok {
						value = x
					}
				}
				arm.SetField("value", value)
			}
		})
		return
	}
	variable := vars[selected]
	for i, arm := range n.Blocks {
		c.ui.PushID(fmt.Sprintf("case:%d", i))
		c.title(fmt.Sprintf("%d → %s", i+1, edgeTarget(arm, "next")))
		prev, _ := arm.Field("value")
		if val, ok, err := scalar(c, "test", variable, prev); err != nil {
			v.editErr = err
		} else if ok {
			v.editErr = v.edit(attr(n), func(b *aetext.Node) { b.Blocks[i].SetField("value", val) })
		}
		if len(n.Blocks) > 1 && c.button("removeCase", i18n.Tr("editor.dialogue.remove_case", "Remove case")) {
			v.editErr = v.edit(attr(n), func(b *aetext.Node) { b.Blocks = slices.Delete(b.Blocks, i, i+1) })
		}
		c.ui.PopID()
	}
	if len(n.Blocks) < dialogue.MaxOptions && c.button("case", i18n.Tr("editor.dialogue.new_case", "Add case")) {
		if value, ok := caseLiteral(variable, n); ok {
			v.editErr = v.edit(attr(n), func(b *aetext.Node) {
				b.Blocks = append(b.Blocks, caseNode(value, edgeTarget(b, "default")))
			})
		} else {
			v.editErr = fmt.Errorf("%s", i18n.Tr("editor.dialogue.no_case", "No unused case value available"))
		}
	}
}

func setDeadline(n *aetext.Node, ticks int64, event string) {
	if n.Head == "wait" {
		if event == "" {
			n.RemoveField("event")
			n.RemoveField("receive")
			n.RemoveField("timeout")
			n.SetField("ticks", aetext.Int(ticks))
			return
		}
		n.SetField("event", aetext.String(event))
	}
	if ticks == 0 {
		n.RemoveField("ticks")
		n.RemoveField("timeout")
		return
	}
	n.SetField("ticks", aetext.Int(ticks))
	if _, ok := n.Field("timeout"); !ok {
		port := "next"
		if n.Head == "choice" {
			port = "fallback"
		} else if n.Head == "action" {
			port = "failed"
		}
		n.SetField("timeout", route(fresh(), edgeTarget(n, port)))
	}
}

func (v *graphView) deadlinePanel(c *column, n *aetext.Node) {
	t, _ := n.Field("ticks")
	event := stringValue(n, "event")
	if n.Head == "wait" {
		useEvent := event != ""
		if widgets.ToggleButton(c.ui, c.ui.ID("waitEvent"), c.row(), i18n.Tr("editor.dialogue.wait_event", "Wait for event"), &useEvent) {
			if useEvent {
				event = "signal"
			} else {
				event = ""
			}
			v.editErr = v.edit(attr(n), func(b *aetext.Node) { setDeadline(b, max(1, t.Int), event) })
			return
		}
		if useEvent {
			names := []string{i18n.Tr("editor.dialogue.no_payload", "No event payload")}
			for _, d := range destinations(variables(v.parsed), "set") {
				names = append(names, stringValue(d, "name"))
			}
			at := max(0, slices.Index(names, stringValue(n, "receive")))
			if widgets.Combo(c.ui, c.ui.ID("receive"), c.row(), &at, names, false) {
				v.editErr = v.edit(attr(n), func(b *aetext.Node) {
					if at == 0 {
						b.RemoveField("receive")
					} else {
						b.SetField("receive", aetext.String(names[at]))
					}
				})
				return
			}
		}
	}
	if n.Head == "action" {
		_, enabled := n.Field("argument")
		if widgets.ToggleButton(c.ui, c.ui.ID("useArg"), c.row(), i18n.Tr("editor.dialogue.use_argument", "Command argument"), &enabled) {
			v.editErr = v.edit(attr(n), func(b *aetext.Node) {
				if enabled {
					b.SetField("argument", aetext.String("target"))
				} else {
					b.RemoveField("argument")
				}
			})
			return
		}
	}
	if n.Head != "wait" || event != "" {
		active := t.Int > 0
		if widgets.ToggleButton(c.ui, c.ui.ID("deadline"), c.row(), i18n.Tr("editor.dialogue.timeout", "Timeout edge"), &active) {
			var ticks int64
			if active {
				ticks = 60
			}
			v.editErr = v.edit(attr(n), func(b *aetext.Node) { setDeadline(b, ticks, event) })
			return
		}
	}
	if t.Int > 0 {
		c.title(i18n.Tr("editor.dialogue.delay", "Duration in fixed ticks"))
		if next, ok, err := scalar(c, "ticks:"+attr(n), &aetext.Node{}, t); err != nil {
			v.editErr = err
		} else if ok {
			v.editErr = v.edit(attr(n), func(b *aetext.Node) { b.SetField("ticks", next) })
		}
	}
}

func setArg(n *aetext.Node, name string, value aetext.Value) {
	old, _ := n.Field("args")
	args := &aetext.Node{Fields: old.Obj}
	if value.Kind == aetext.VInvalid {
		args.RemoveField(name)
	} else {
		args.SetField(name, value)
	}
	if len(args.Fields) == 0 {
		n.RemoveField("args")
	} else {
		n.SetField("args", aetext.Struct(args.Fields...))
	}
}

func (v *graphView) callPanel(c *column, n *aetext.Node) {
	var names, entries []string
	entry := stringValue(n, "entry")
	current := v.parsed.Blocks[v.index[entry]]
	for _, b := range v.parsed.Blocks {
		if b.Head == "entry" && stringValue(b, "returns") == stringValue(current, "returns") {
			names = append(names, stringValue(b, "name"))
			entries = append(entries, attr(b))
		}
	}
	at := slices.Index(entries, entry)
	if widgets.Combo(c.ui, c.ui.ID("callee"), c.row(), &at, names, false) {
		v.editErr = v.edit(attr(n), func(b *aetext.Node) { b.SetField("entry", aetext.String(entries[at])) })
		return
	}
	if c.button("toEntry", i18n.Tr("editor.dialogue.to_entry", "Go to called entry")) {
		v.focusCard(entry)
		v.panel.offset = 0
		return
	}
	vars := variables(v.parsed)
	args, _ := n.Field("args")
	values := aetext.Node{Fields: args.Obj}
	for _, d := range vars {
		if stringValue(d, "scope") != "parameter" {
			continue
		}
		name := stringValue(d, "name")
		value, override := values.Field(name)
		c.ui.PushID("argument:" + name)
		if widgets.ToggleButton(c.ui, c.ui.ID("supply"), c.row(), name+" · "+stringValue(d, "type"), &override) {
			value = aetext.Value{}
			if override {
				value = operandDefault("set", d)
			}
			v.editErr = v.edit(attr(n), func(b *aetext.Node) { setArg(b, name, value) })
		} else if override {
			if x, ok, err := operandField(c, d, vars, value); err != nil {
				v.editErr = err
			} else if ok {
				v.editErr = v.edit(attr(n), func(b *aetext.Node) { setArg(b, name, x) })
			}
		}
		c.ui.PopID()
	}
}
