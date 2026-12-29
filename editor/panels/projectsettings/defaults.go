package projectsettings

import (
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/projectedit"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/engine/settings/settingsui"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const narrowRegistry = 380

type ownerPage struct {
	owner string
	title string
}

func (p *Panel) projectOwners() []ownerPage {
	st := p.d.Settings
	if st == nil {
		return nil
	}
	var out []ownerPage
	st.Each(func(_ es.Key, d *es.Desc) {
		if !d.Flags.Has(es.Project) {
			return
		}
		for _, o := range out {
			if o.owner == d.Owner {
				return
			}
		}
		title := es.CategoryText(d.Category)
		if d.Category == "" {
			title = d.Owner
		}
		out = append(out, ownerPage{owner: d.Owner, title: title})
	})
	return out
}

func (p *Panel) hasDefaults(owner string) bool {
	for _, o := range p.projectOwners() {
		if o.owner == owner {
			return true
		}
	}
	return false
}

func (p *Panel) tabs(ui *core.Context, id string) int {
	row := ui.Cursor().Next(0)
	w := min(140, row.W/2-2)
	for i, label := range [2]string{i18n.Tr("editor.projectsettings.tab_settings", "Settings"), i18n.Tr("editor.projectsettings.tab_defaults", "Defaults")} {
		on := p.tab[id] == i
		if widgets.ToggleButton(ui, core.IDSeq(ui.ID("tab"), i), mathx.Rect{X: row.X + float32(i)*(w+4), Y: row.Y, W: w, H: row.H}, label, &on) {
			p.tab[id] = i
		}
	}
	return p.tab[id]
}

func (p *Panel) drawDefaults(ui *core.Context, owner string) bool {
	return p.drawValues(ui, func(d *es.Desc) bool { return d.Owner == owner })
}

func (p *Panel) drawValues(ui *core.Context, include func(*es.Desc) bool) bool {
	st := p.d.Settings
	if st == nil {
		return false
	}
	widgets.LabelWrapped(ui, i18n.Tr("editor.projectsettings.starting_values_of_player_settings", "Starting values of player settings. Players change them in the game settings; this page sets what a new player gets."), true)
	widgets.Separator(ui)
	p.chooseLayer(ui)
	resolved, err := p.resolve(p.layer)
	if err != nil {
		widgets.LabelWrapped(ui, err.Error(), true)
	}
	if len(resolved.Unavailable) != 0 {
		widgets.LabelWrapped(ui, i18n.Tr("editor.projectsettings.missing_provider", "Enable a compatible module before exporting these defaults")+" · "+strings.Join(resolved.Unavailable, ", "), true)
	}
	var other es.Resolution
	if p.compareLayers {
		other, err = p.resolve(p.peer)
		if err != nil {
			widgets.LabelWrapped(ui, err.Error(), true)
		}
	}
	changed := false
	value := func(k es.Key) schema.Value {
		if v, ok := resolved.Values[k]; ok {
			return v
		}
		return st.Desc(k).Default
	}
	put := func(k es.Key, v schema.Value) {
		if err := p.putDefault(k, v); err != nil {
			p.err = err.Error()
			return
		}
		changed = true
	}
	p.ed.HasOverride = p.hasValue
	p.ed.ResetOverride = func(k es.Key) {
		if p.hasValue(k) {
			p.inherit(k)
			changed = true
		}
	}
	p.ed.ResetHint = p.resetHint
	defer func() { p.ed.HasOverride = nil; p.ed.ResetOverride = nil; p.ed.ResetHint = nil }()
	st.Each(func(k es.Key, d *es.Desc) {
		if !include(d) || !d.Flags.Has(es.Project) {
			return
		}
		if row := settingsui.PairedVolume(st, k); row != 0 && st.Desc(row).Flags.Has(es.Project) && include(st.Desc(row)) {
			return
		}
		if !p.inScope(k) {
			m := settingsui.Partner(st, k)
			if m == 0 || !p.inScope(m) {
				return
			}
		}
		if p.compareLayers {
			p.compareDefault(ui, k, resolved, other)
		}
		if d.Preset && p.defaults(p.layer).IsBuild() {
			widgets.LabelWrapped(ui, d.Text()+" · "+st.FormatValue(k, value(k))+" · "+i18n.Tr("editor.projectsettings.inherited_quality", "Select quality on the platform layer."), true)
			return
		}
		if st.ProjectLocked(k) {
			widgets.LabelWrapped(ui, d.Owner+" · "+d.Text()+" — "+i18n.Tr("editor.projectsettings.owner_version", "Check the module version in Problems before editing."), true)
			return
		}
		ui.PushID(d.ID)
		y := ui.Cursor().Y
		v := value(k)
		if m := settingsui.Partner(st, k); m != 0 && st.Desc(m).Flags.Has(es.Project) {
			if p.compareLayers {
				p.compareDefault(ui, m, resolved, other)
			}
			mv := value(m)
			vc, mc := p.ed.Pair(ui, st, k, &v, m, &mv)
			if vc {
				put(k, v)
			}
			if mc {
				put(m, mv)
			}
		} else if p.ed.Field(ui, st, k, &v) {
			put(k, v)
		}
		c := ui.Cursor()
		row := mathx.Rect{X: c.X, Y: y, W: c.W, H: c.Y - y}
		if clip, ok := ui.ClipRect(); row.Contains(ui.Mouse()) && (!ok || clip.Contains(ui.Mouse())) {
			p.hoverKey = d.ID
			if ui.MousePressed(input.MouseLeft) {
				p.selectedKey = d.ID
			}
		}
		ui.PopID()
	})
	return changed
}

func sourceColor(th *core.Theme, l es.Layer) mathx.Color {
	switch l {
	case es.LayerProject:
		return th.Text
	case es.LayerUser:
		return th.Accent
	case es.LayerSession:
		return th.Warn
	}
	return th.TextDim
}

func (p *Panel) drawRegistry(ui *core.Context) bool {
	st := p.d.Settings
	th := &ui.Theme
	widgets.SearchField(ui, ui.ID("filter"), ui.Cursor().Next(0), &p.filter)
	q := strings.ToLower(strings.TrimSpace(p.filter))
	sources := [es.LayerSession + 1]string{
		es.LayerDefault: i18n.Tr("editor.projectsettings.source.default", "default"),
		es.LayerProject: i18n.Tr("editor.projectsettings.source.project", "project"),
		es.LayerUser:    i18n.Tr("editor.projectsettings.source.user", "user"),
		es.LayerSession: i18n.Tr("editor.projectsettings.source.session", "session"),
	}
	var srcW float32
	for _, name := range sources {
		srcW = max(srcW, ui.TextSize(name).X+16)
	}
	cell := func(r mathx.Rect, s string, col mathx.Color) {
		ui.Text(widgets.Elide(ui, s, r.W-8), mathx.Vec2{X: r.X + 4, Y: ui.TextY(r)}, col)
	}
	split := func(r mathx.Rect) (mathx.Rect, mathx.Rect, mathx.Rect) {
		srcW := min(srcW, r.W*.48)
		rest := max(0, r.W-srcW)
		nameW := rest * 0.55
		return mathx.Rect{X: r.X, Y: r.Y, W: nameW, H: r.H},
			mathx.Rect{X: r.X + nameW, Y: r.Y, W: rest - nameW, H: r.H},
			mathx.Rect{X: r.X + rest, Y: r.Y, W: srcW, H: r.H}
	}
	hr := ui.Cursor().Next(0)
	a, b, c := split(hr)
	cell(a, i18n.Tr("editor.projectsettings.col_setting", "Setting"), th.TextDim)
	if hr.W >= narrowRegistry {
		cell(b, i18n.Tr("editor.projectsettings.col_value", "Value"), th.TextDim)
	}
	cell(c, i18n.Tr("editor.projectsettings.col_source", "Source"), th.TextDim)
	owner, shown := "", 0
	st.Each(func(k es.Key, d *es.Desc) {
		label := d.Text()
		if !d.Matches(q, "en") && !d.Matches(q, "ru") {
			return
		}
		if d.Owner != owner {
			owner = d.Owner
			if shown > 0 {
				ui.Cursor().Next(4)
			}
			widgets.Label(ui, inspectTitle(owner))
		}
		shown++
		r := ui.Cursor().Next(0)
		stacked := r.W < narrowRegistry
		if stacked {
			r.H += th.RowHeight - 4
			ui.Cursor().Y += th.RowHeight - 4
		}
		id := core.IDSeq(ui.ID("reg"), int(k))
		if ui.Clicked(id, r) && ui.Clipboard != nil {
			ui.Clipboard.SetText(d.ID)
		}
		if ui.MouseOver(id, r) {
			p.hoverKey = d.ID
			if ui.MousePressed(input.MouseLeft) {
				p.selectedKey = d.ID
			}
			ui.RoundRect(r, th.Radius.Menu, th.WidgetHot)
		}
		if ui.Flash != "" && strings.EqualFold(ui.Flash, label) {
			if k := 1 - float32(ui.Time-ui.FlashAt)/2; k > 0 {
				fc := th.Accent
				fc.A = 0.28 * k
				ui.RoundRect(r, th.Radius.Menu, fc)
			}
			if !ui.FlashSeen {
				ui.FlashY, ui.FlashSeen = r.Y, true
			}
		}
		line := mathx.Rect{X: r.X, Y: r.Y, W: r.W, H: th.RowHeight}
		a, b, c := split(line)
		src := st.Source(k)
		val := st.Format(k)
		if val == "" {
			val = "—"
		}
		if stacked {
			a.W = line.W - c.W
			cell(a, label, th.Text)
			cell(mathx.Rect{X: r.X + 10, Y: r.Y + th.RowHeight - 4, W: r.W - 10, H: th.RowHeight}, val, th.TextDim)
		} else {
			cell(a, label, th.Text)
			cell(b, val, th.Text)
		}
		badge := mathx.Rect{X: c.X + 2, Y: line.Y + 3, W: c.W - 4, H: line.H - 6}
		if src != es.LayerDefault {
			bg := sourceColor(th, src)
			bg.A = 0.18
			ui.RoundRect(badge, th.Radius.Button, bg)
		}
		ui.TextIn(badge, widgets.Elide(ui, sources[src], badge.W-4), sourceColor(th, src), core.AlignCenter)
		if !ui.Hovered(id) {
			return
		}
		hint := d.ID + "\n" + projectedit.SettingHint(st, k, p.DefaultsPreview(k))
		hint += "\n" + i18n.Tr("editor.projectsettings.copy_id", "Click to copy the setting ID")
		widgets.Tooltip(ui, id, hint)
	})
	if shown == 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.projectsettings.no_setting_matches", "No setting matches"))
	}
	return false
}

func inspectTitle(owner string) string {
	if owner == "" {
		return ""
	}
	return strings.ToUpper(owner[:1]) + owner[1:]
}
