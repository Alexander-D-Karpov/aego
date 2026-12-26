package editor

import (
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/ui/widgets"
)

func bindingTargets(e *uidoc.Element) []string {
	var keys []string
	switch e.Kind {
	case "slider", "stepper", "progress":
		keys = []string{"value", "min", "max"}
	case "checkbox", "toggle":
		keys = []string{"checked"}
	case "button":
		return []string{"text", "visible", "enabled", "payload"}
	case "list", "dropdown", "tabs":
		keys = []string{"selection"}
	}
	return append(keys, "text", "visible", "enabled")
}

func accepts(b *uidoc.Binding, k schema.Kind) bool {
	number := k >= schema.KindInt32 && k <= schema.KindFloat64 || k == schema.KindEnum && !b.Editable()
	switch b.Target {
	case "text":
		return k == schema.KindString || !b.Editable() && (k == schema.KindBool || number)
	case "selection", "payload":
		return k == schema.KindString
	case "checked", "visible", "enabled":
		if b.Transform == "positive" {
			return number
		}
		return k == schema.KindBool
	}
	return number
}
func (p fields) paths(b *uidoc.Binding) ([]string, map[string]schema.Kind) {
	var list []string
	kinds := map[string]schema.Kind{}
	add := func(path string, k schema.Kind) {
		if accepts(b, k) {
			list = append(list, path)
			kinds[path] = k
		}
	}
	var types []*schema.TypeDescriptor
	switch b.Source {
	case "locale":
		if p.table != nil {
			for _, e := range p.table.Entries {
				if len(e.Params) == 0 {
					add(e.Key(), schema.KindString)
				}
			}
		}
	case "component":
		if p.ed.Types != nil {
			types = p.ed.Types.Schema().Components()
		}
	case "script":
		if sc := p.ed.Scene(); sc != nil {
			types = sc.Registry().Scripts()
		}
	case "setting":
		if p.ed.SettingTypes != nil {
			p.ed.SettingTypes(add)
		}
	case "action":
		if p.ed.Project != nil {
			for _, node := range p.ed.Project.Extra {
				if node.Head == "input" {
					for _, action := range node.Blocks {
						if action.Head == "action" {
							name, _ := action.Field("name")
							add(name.Ident+name.Str, schema.KindBool)
						}
					}
				}
			}
		}
	}
	for _, td := range types {
		if td.Hidden {
			continue
		}
		for _, fd := range td.Fields {
			if b.Editable() && (fd.Flags.Has(schema.FlagReadOnly) || b.Source == "component" && fd.Set == nil) {
				continue
			}
			if b.Source == "component" && fd.Get == nil {
				continue
			}
			if accepts(b, fd.Kind) {
				add(td.FullName+"."+fd.Name, fd.Kind)
			}
		}
	}
	slices.Sort(list)
	return list, kinds
}

func (v *screenView) sampleValue(b uidoc.Binding, x schema.Value) {
	if v.sample == nil {
		v.sample = map[string]schema.Value{}
	}
	v.sample[b.Source+"."+b.Path] = x
	v.sampleVersion++
}
func (p fields) sampleField(b uidoc.Binding, k schema.Kind) {
	if b.Path == "" || b.Source == "locale" {
		return
	}
	ui := p.ui
	key := b.Source + "." + b.Path
	cur := p.sample[key]
	if k == schema.KindInvalid {
		switch {
		case b.Transform == "positive":
			k = schema.KindFloat32
		case b.Target == "checked" || b.Target == "enabled" || b.Target == "visible":
			k = schema.KindBool
		case b.Target == "text" || b.Target == "selection" || b.Target == "payload":
			k = schema.KindString
		default:
			k = schema.KindFloat32
		}
	}
	label := i18n.Tr("editor.gameui.sample", "Sample") + " · " + k.String()
	ui.PushID(key)
	defer ui.PopID()
	switch k {
	case schema.KindString:
		x := cur.S
		if _, done := widgets.TextFieldRect(ui, ui.ID("str"), widgets.Field(ui, label), &x, false); done {
			p.sampleValue(b, schema.String(x))
		}
	case schema.KindBool:
		x := cur.I != 0
		if widgets.Checkbox(ui, label, &x) {
			p.sampleValue(b, schema.Bool(x))
		}
	default:
		x := []float32{float32(cur.AsFloat())}
		if p.numbers("number", label, x...) {
			p.sampleValue(b, schema.Value{Kind: k, F: float64(x[0]), I: int64(x[0])})
		}
	}
}
func (p fields) bindings() {
	ui, e, a := p.ui, p.e, &p.inspectors
	labels := make([]string, 0, len(e.Bindings)+1)
	for _, b := range e.Bindings {
		labels = append(labels, b.Target+" ← "+b.Path)
	}
	labels = append(labels, i18n.Tr("editor.gameui.new_binding", "New binding"))
	a.binding = min(a.binding, len(e.Bindings))
	if widgets.Combo(ui, ui.ID("edge"), ui.Cursor().Next(0), &a.binding, labels, false) || !a.editingBinding {
		a.editingBinding = true
		a.data = uidoc.Binding{Target: bindingTargets(e)[0], Source: "param", Mode: "read"}
		if a.binding < len(e.Bindings) {
			a.data = e.Bindings[a.binding]
		}
	}
	b := &a.data
	b.Target, _ = p.options("to", i18n.Tr("editor.gameui.to", "Target"), b.Target, bindingTargets(e)...)
	b.Mode, _ = p.options("mode", i18n.Tr("editor.gameui.update", "Update"), b.Mode, "read", "once", "commit")
	if name, ok := p.options("from", i18n.Tr("editor.gameui.from", "Source"), b.Source, "param", "component", "script", "setting", "action", "locale"); ok {
		b.Source = name
		b.Path = ""
	}
	option := func(key, label string, x *string, names ...string) {
		if value, ok := p.options(key, label, *x, append([]string{"—"}, names...)...); ok {
			if value == "—" {
				value = ""
			}
			*x = value
		}
	}
	option("transform", i18n.Tr("editor.gameui.transform", "Transform"), &b.Transform, "positive", "invert", "normalize")
	if b.Target == "value" {
		option("round", i18n.Tr("editor.gameui.round", "Rounding"), &b.Round, "nearest", "floor", "ceil", "truncate")
	} else {
		b.Round = ""
	}
	if b.Target == "text" {
		widgets.TextFieldRect(ui, ui.ID("format"), widgets.Field(ui, i18n.Tr("editor.gameui.format", "Format")), &b.Format, false)
	} else {
		b.Format = ""
	}
	list, kinds := p.paths(b)
	if len(list) > 0 {
		if x, ok := p.options("known", i18n.Tr("editor.gameui.available", "Compatible fields"), b.Path, append([]string{"…"}, list...)...); ok && x != "…" {
			b.Path = x
		}
	}
	widgets.TextFieldRect(ui, ui.ID("path"), widgets.Field(ui, i18n.Tr("editor.gameui.path", "Model path")), &b.Path, false)
	widgets.Checkbox(ui, i18n.Tr("editor.gameui.optional", "Optional"), &b.Optional)
	if b.Path == "" {
		widgets.LabelWrapped(ui, i18n.Tr("editor.gameui.missing_path", "Enter a path to the model field."), true)
		return
	}
	if len(kinds) > 0 && kinds[b.Path] == schema.KindInvalid {
		widgets.LabelWrapped(ui, i18n.Tr("editor.gameui.no_source", "No compatible field in the current model."), true)
	}
	p.sampleField(*b, kinds[b.Path])
	if widgets.Button(ui, i18n.Tr("editor.gameui.apply_binding", "Apply binding")) {
		p.commit(p.current.SetBinding(e.ID, a.binding, b))
	}
	if a.binding < len(e.Bindings) && widgets.Button(ui, i18n.Tr("editor.gameui.unbind", "Remove binding")) {
		p.commit(p.current.SetBinding(e.ID, a.binding, nil))
	}
}
func (p fields) simulate() {
	ui, v := p.ui, p.screenView
	widgets.Combo(ui, ui.ID("screen"), widgets.Field(ui, i18n.Tr("editor.gameui.device", "Screen")), &v.deviceIndex, []string{i18n.Tr("editor.gameui.original", "Document size"), "1920 × 1080", "844 × 390", "1024 × 768", "3440 × 1440"}, false)
	p.languageOptions()
	widgets.Combo(ui, ui.ID("owner"), widgets.Field(ui, i18n.Tr("editor.gameui.player", "Player")), &v.player, []string{"1", "2", "3", "4"}, false)
	widgets.Checkbox(ui, i18n.Tr("editor.gameui.portrait", "Portrait"), &v.portrait)
	widgets.Checkbox(ui, i18n.Tr("editor.gameui.split", "Split screen"), &v.split)
	widgets.Checkbox(ui, i18n.Tr("editor.gameui.safe", "Safe area"), &v.showSafe)
	widgets.Checkbox(ui, i18n.Tr("editor.gameui.contrast", "High contrast"), &v.contrast)
	widgets.Checkbox(ui, i18n.Tr("editor.gameui.pad", "Gamepad"), &v.controller)
	for _, it := range []struct {
		label string
		value *float32
		low   float32
	}{{"DPI", &v.density, 1}, {i18n.Tr("editor.gameui.text_scale", "Text scale"), &v.textScale, .5}} {
		x := []float32{*it.value}
		if x[0] == 0 {
			x[0] = 1
		}
		if p.numbers(it.label, it.label, x...) {
			*it.value = mathx.Clamp(x[0], it.low, 4)
		}
	}
	for _, b := range p.e.Bindings {
		widgets.LabelWrapped(ui, strings.Join([]string{b.Source, b.Path}, " · "), false)
		_, kinds := p.paths(&b)
		p.sampleField(b, kinds[b.Path])
	}
	if widgets.Button(ui, i18n.Tr("editor.gameui.reset_preview", "Reset preview")) {
		v.sample = nil
		v.sampleVersion++
	}
	widgets.LabelWrapped(ui, i18n.Tr("editor.gameui.isolated", "Interact changes only this preview. Use Play to test gameplay and saved settings."), false)
	if !v.interact {
		widgets.LabelDim(ui, fmt.Sprintf("%.0f × %.0f", v.device.W, v.device.H))
	}
}
