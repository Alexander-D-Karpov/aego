package scripteditor

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/editor/core/projectedit"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/script/langsvc"
)

func (p *Panel) settingArgument(arg langsvc.StringArgument) bool {
	keys := p.host.d.SettingKeys
	return keys.Accepts != nil && arg.Module == keys.Module
}

func (p *Panel) settingAt(off int) (*settings.Desc, settings.Key, bool) {
	st := p.host.d.Settings
	if st == nil || !p.synced() {
		return nil, 0, false
	}
	file, ok := p.file()
	if !ok {
		return nil, 0, false
	}
	arg, ok := langsvc.HostStringAt(p.snap, file, uint32(off))
	if !ok || !p.settingArgument(arg) || arg.Index != 0 {
		return nil, 0, false
	}
	k := st.Key(arg.Value)
	if k == 0 {
		st.Each(func(key settings.Key, d *settings.Desc) {
			if slices.Contains(d.Former, arg.Value) {
				k = key
			}
		})
	}
	d := st.Desc(k)
	if d == nil || !p.host.d.SettingKeys.Accepts(arg.Function, d) {
		return nil, 0, false
	}
	return d, k, arg.Value != d.ID
}

func (p *Panel) settingHover(h *hoverState) bool {
	d, k, renamed := p.settingAt(h.off)
	if d == nil {
		return false
	}
	st := p.host.d.Settings
	hint := i18n.Tr("editor.scripteditor.setting_value", "{name} · {value} ({layer})", i18n.Str("name", d.Text()), i18n.Str("value", st.Format(k)), i18n.Str("layer", projectedit.LayerName(st.Source(k))))
	if renamed {
		hint = i18n.Tr("editor.scripteditor.setting_renamed", "This key was renamed. Press Ctrl+Space to insert {key}.", i18n.Str("key", d.ID)) + "\n" + hint
	}
	var preview string
	if p.host.d.DefaultsPreview != nil {
		preview = p.host.d.DefaultsPreview(k)
	}
	hint += "\n" + projectedit.SettingHint(st, k, preview)
	h.info = langsvc.Hover{Signature: d.ID + " · " + d.Kind.String(), Doc: hint + "\n" + i18n.Tr("editor.scripteditor.setting_open", "F12 opens Project Settings. F1 opens the setting reference."), Ref: p.host.d.SettingKeys.Guide}
	h.ok = true
	return true
}

func (p *Panel) completeSetting(arg langsvc.StringArgument) bool {
	st := p.host.d.Settings
	if st == nil || !p.settingArgument(arg) || arg.Index != 0 {
		return false
	}
	c := p.doc.Code
	start, end := int(arg.Span.Start)+1, int(arg.Span.End)-1
	if start < 1 || start > c.Cursor() || end < c.Cursor() || end >= c.Len() || end-start > 1024 || string(c.Slice(start, end-start+1, nil)) != arg.Value+"\"" {
		return false
	}
	var items []langsvc.Item
	st.Each(func(_ settings.Key, d *settings.Desc) {
		if p.host.d.SettingKeys.Accepts(arg.Function, d) {
			item := langsvc.Item{Kind: langsvc.ItemProperty, Label: d.ID, Insert: d.ID, Detail: d.Text(), Doc: d.Help()}
			if slices.Contains(d.Former, arg.Value) {
				item.Label = arg.Value + " → " + d.ID
				items = append([]langsvc.Item{item}, items...)
			} else {
				items = append(items, item)
			}
		}
	})
	p.comp = compState{open: true, start: start, items: items, setting: true}
	p.refilter()
	return true
}

// Replace the whole key when completing in the middle of an existing literal.
func (p *Panel) settingEnd() int {
	c := p.doc.Code
	off := c.Cursor()
	line := c.Line(off)
	tail := c.LineBytes(line, nil)[off-c.LineStart(line):]
	if end := strings.IndexByte(string(tail), '"'); end >= 0 {
		return off + end
	}
	return off
}
