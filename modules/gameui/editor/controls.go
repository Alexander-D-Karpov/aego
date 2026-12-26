package editor

import (
	"fmt"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/ui/widgets"
)

func (p fields) control() {
	e, ui := p.e, p.ui
	c := e.Control
	name := e.Name
	if _, end := widgets.TextFieldRect(ui, ui.ID("label"), widgets.Field(ui, i18n.Tr("editor.gameui.name", "Name")), &name, false); end {
		p.commit(p.current.Change(e.ID, func(n *aetext.Node) { n.Label = name }))
	}
	if e.Kind != "label" && e.Kind != "button" {
		p.text("text", i18n.Tr("editor.gameui.text", "Text"), e.Text)
	}
	k, _ := uidoc.Describe(e.Kind)
	if k.Events != "" {
		if e.Kind != "button" {
			p.text("action", i18n.Tr("editor.gameui.action", "Action"), e.Action)
		}
		widgets.LabelWrapped(ui, k.Events, false)
		if k.Focusable && e.Action != "" {
			both := i18n.Tr("editor.gameui.both_events", "Both callbacks")
			if x, ok := p.options("scriptEvent", i18n.Tr("editor.gameui.script_event", "Script event"), c.ScriptEvent, both, uidoc.ScriptAction, uidoc.ScriptCommand); ok {
				if x == both {
					p.change("scriptEvent", aetext.Value{})
				} else {
					p.change("scriptEvent", aetext.Ident(x))
				}
			}
		}
	}
	p.flag("visible", i18n.Tr("editor.gameui.visible", "Visible"), e.Visible)
	p.flag("enabled", i18n.Tr("editor.gameui.enabled", "Enabled"), e.Enabled)
	p.text("accessibleName", i18n.Tr("editor.gameui.accessible", "Accessible name"), c.Name)
	p.text("accessibleKey", i18n.Tr("editor.gameui.access_key", "Accessible name key"), c.NameKey)
	p.text("tooltipKey", i18n.Tr("editor.gameui.tip_key", "Tooltip key"), c.TooltipKey)
	if e.Kind == "textInput" {
		p.text("placeholderKey", i18n.Tr("editor.gameui.placeholder_key", "Placeholder key"), c.PlaceholderKey)
	}
	p.text("tooltip", i18n.Tr("editor.gameui.tooltip", "Tooltip"), c.Tooltip)
	if c.Tooltip != "" {
		p.number("tooltipDelay", i18n.Tr("editor.gameui.hold", "Delay (s)"), c.Delay)
	}
	p.enum("hit", i18n.Tr("editor.gameui.hit", "Hit test"), c.Hit, "auto", "pass", "block")
	if e.Kind == "dialog" || e.Kind == "popup" || e.Kind == "notice" {
		p.flag("open", i18n.Tr("editor.gameui.open", "Open initially"), c.Open)
	}
	if e.Kind == "dialog" || e.Kind == "popup" {
		p.flag("pause", i18n.Tr("editor.gameui.request_pause", "Pause game"), c.Pause)
	}
	if e.Kind == "dialog" || e.Kind == "button" && !c.Target.IsZero() {
		p.flag("menu", i18n.Tr("editor.gameui.menu", "Menu shortcut"), c.Menu)
	}
	if !c.Pause {
		p.flag("gameTime", i18n.Tr("editor.gameui.game_clock", "Use game time"), c.GameTime)
	}
	switch e.Kind {
	case "checkbox", "toggle":
		p.flag("checked", i18n.Tr("editor.gameui.checked", "Checked"), c.Checked)
	case "radio":
		p.text("group", i18n.Tr("editor.gameui.group", "Group"), c.Group)
		p.text("key", i18n.Tr("editor.gameui.key", "Key"), c.Key)
	case "textInput":
		p.text("placeholder", i18n.Tr("editor.gameui.placeholder", "Placeholder"), c.Placeholder)
		p.enum("validator", i18n.Tr("editor.gameui.validate", "Validation"), c.Validator, "none", "required", "integer")
		p.flag("multiline", i18n.Tr("editor.gameui.multiline", "Multiple lines"), c.Multiline)
		p.number("maxLength", i18n.Tr("editor.gameui.char_limit", "Character limit"), float32(c.MaxLength))
	case "slot":
		p.text("itemType", i18n.Tr("editor.gameui.item_type", "Item type"), c.ItemType)
		p.text("item", i18n.Tr("editor.gameui.item", "Item"), c.Item)
		p.text("accept", i18n.Tr("editor.gameui.accept", "Accepted type"), c.Accept)
	case "button":
		p.linkButton("target", i18n.Tr("editor.gameui.opens", "Opens"), c.Target)
		p.flag("close", i18n.Tr("editor.gameui.close", "Close dialog"), c.Close)
		if x, ok := p.options("settingsAction", i18n.Tr("editor.gameui.settings_action", "Apply settings"), c.Settings, "—", "apply", "cancel"); ok {
			if x == "—" {
				p.change("settingsAction", aetext.Value{})
			} else {
				p.change("settingsAction", aetext.Ident(x))
			}
		}
	case "slider", "stepper", "progress":
		p.number("range", i18n.Tr("editor.gameui.range", "Range"), c.Min, c.Max)
		p.number("value", i18n.Tr("editor.gameui.value", "Value"), c.Value)
		if e.Kind != "progress" {
			p.number("step", i18n.Tr("editor.gameui.step", "Step"), c.Step)
		}
		dir := "right"
		if c.Vertical {
			dir = "down"
		}
		if c.Reverse {
			dir = "left"
			if c.Vertical {
				dir = "up"
			}
		}
		p.enum("direction", i18n.Tr("editor.gameui.direction", "Direction"), dir, "right", "down", "left", "up")
	case "list", "dropdown", "tabs":
		p.choices()
	}
}
func (p fields) choices() {
	a, ui := &p.inspectors, p.ui
	opts := p.e.Control.Options
	a.choice = min(a.choice, max(0, len(opts)-1))
	row := ui.Cursor().Next(0)
	op := bar(ui, row, "‹", fmt.Sprintf("%d/%d", min(len(opts), a.choice+1), len(opts)), "›", "+", "−")
	switch op {
	case 0:
		a.choice = max(0, a.choice-1)
	case 2:
		a.choice = min(a.choice+1, max(0, len(opts)-1))
	case 3, 4:
		if op == 4 && len(opts) == 0 {
			return
		}
		p.commit(p.current.Change(p.e.ID, func(n *aetext.Node) {
			items, _ := n.Field("options")
			if op == 3 {
				key := fmt.Sprint(len(opts) + 1)
				used := map[string]bool{}
				for _, q := range opts {
					used[q.Key] = true
				}
				for j := len(opts) + 2; used[key]; j++ {
					key = fmt.Sprint(j)
				}
				items.List = append(items.List, aetext.Struct(aetext.Field{Name: "id", Value: aetext.String(key)}, aetext.Field{Name: "label", Value: aetext.String(key)}))
				a.choice = len(opts)
			} else {
				if p.e.Control.Key == opts[a.choice].Key {
					n.RemoveField("key")
				}
				items.List = append(items.List[:a.choice], items.List[a.choice+1:]...)
			}
			n.SetField("options", aetext.List(items.List...))
		}))
		return
	}
	if len(opts) == 0 {
		return
	}
	q := opts[a.choice]
	ui.PushID(q.Key)
	defer ui.PopID()
	_, end := widgets.TextFieldRect(ui, ui.ID("option"), widgets.Field(ui, i18n.Tr("editor.gameui.option", "Option")), &q.Label, false)
	if widgets.Checkbox(ui, i18n.Tr("editor.gameui.disabled", "Disabled"), &q.Disabled) || end {
		p.commit(p.current.Change(p.e.ID, func(n *aetext.Node) {
			items, _ := n.Field("options")
			obj := aetext.Node{Fields: items.List[a.choice].Obj}
			obj.SetField("label", aetext.String(q.Label))
			obj.SetField("disabled", aetext.Bool(q.Disabled))
			items.List[a.choice].Obj = obj.Fields
			n.SetField("options", items)
		}))
	}
	if !q.Disabled && widgets.Button(ui, i18n.Tr("editor.gameui.choose_default", "Make default")) {
		p.change("key", aetext.String(q.Key))
	}
}
