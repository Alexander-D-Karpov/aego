package projectsettings

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/engine/settings/settingsui"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project/defaults"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (p *Panel) layerTitle(id string) string {
	switch id {
	case "", "project":
		return i18n.Tr("editor.projectsettings.page_project", "Project")
	case "desktop":
		return i18n.Tr("editor.projectsettings.desktop", "Desktop")
	case "web":
		return "Web"
	}
	doc := p.work
	if doc == nil {
		doc = p.d.Project
	}
	if b, ok := doc.BuildPreset(id); ok && b.ID == id {
		return b.Name + " · " + b.Target
	}
	return id
}

func (p *Panel) chooseLayer(ui *core.Context) {
	ids := []string{"", "desktop", "web"}
	for _, b := range p.work.Builds {
		ids = append(ids, b.ID)
	}
	labels := make([]string, len(ids))
	for i, id := range ids {
		labels[i] = p.layerTitle(id)
	}
	selectID := func(key, label string, id *string) {
		i := slices.Index(ids, *id)
		if i < 0 {
			i = 0
			*id = ""
		}
		if widgets.Combo(ui, ui.ID(key), widgets.Field(ui, label), &i, labels, false) {
			*id = ids[i]
			p.ed.Cancel()
		}
	}
	selectID("layer", i18n.Tr("editor.projectsettings.layer", "Edit defaults for"), &p.layer)
	if widgets.Checkbox(ui, i18n.Tr("editor.projectsettings.compare_layers", "Compare defaults"), &p.compareLayers) && p.compareLayers && p.peer == p.layer {
		p.peer = "web"
		if p.layer == p.peer {
			p.peer = "desktop"
		}
	}
	filters := []string{
		i18n.Tr("editor.projectsettings.all", "All settings"),
		i18n.Tr("editor.projectsettings.changed", "Changed in draft"),
		i18n.Tr("editor.projectsettings.explicit", "Overridden here"),
		i18n.Tr("editor.projectsettings.restart", "Restart required"),
		i18n.Tr("editor.projectsettings.disabled", "Unavailable"),
		i18n.Tr("editor.projectsettings.issues", "With problems"),
	}
	widgets.Combo(ui, ui.ID("scope"), widgets.Field(ui, i18n.Tr("editor.projectsettings.show", "Show")), &p.scopeFilter, filters, false)
	if p.compareLayers {
		selectID("peer", i18n.Tr("editor.projectsettings.compare_with", "Compare with"), &p.peer)
	}
}

func (p *Panel) defaults(id string) defaults.Layer {
	return defaults.Layer{Store: p.d.Settings, Project: p.work, Base: p.proj, ID: id}
}
func (p *Panel) resolve(id string) (es.Resolution, error)  { return p.defaults(id).Resolve() }
func (p *Panel) hasValue(k es.Key) bool                    { _, ok := p.defaults(p.layer).Explicit(k); return ok }
func (p *Panel) inherit(k es.Key)                          { p.defaults(p.layer).Inherit(k) }
func (p *Panel) putDefault(k es.Key, v schema.Value) error { return p.defaults(p.layer).Put(k, v) }

func (p *Panel) describe(k es.Key, r es.Resolution) string {
	st := p.d.Settings
	v, ok := r.Values[k]
	if !ok {
		return st.FormatValue(k, st.Desc(k).Default) + " · " + i18n.Tr("editor.projectsettings.tab_defaults", "Defaults")
	}
	return st.FormatValue(k, v) + " · " + p.layerTitle(r.Origins[k])
}

func (p *Panel) resetHint(k es.Key) string {
	st := p.d.Settings
	paired := settingsui.Partner(st, k)
	if paired != 0 && !st.Desc(paired).Flags.Has(es.Project) {
		paired = 0
	}
	r, err := p.defaults(p.layer).Without(k, paired)
	if err != nil {
		return err.Error()
	}
	var lines []string
	for _, key := range []es.Key{k, paired} {
		if key != 0 && p.hasValue(key) {
			lines = append(lines, st.Desc(key).ID+" → "+p.describe(key, r))
		}
	}
	return p.layerTitle(p.layer) + "\n" + strings.Join(lines, "\n")
}

func (p *Panel) compareDefault(ui *core.Context, k es.Key, a, b es.Resolution) {
	left := p.layerTitle(p.layer) + " · " + p.describe(k, a)
	right := p.layerTitle(p.peer) + " · " + p.describe(k, b)
	widgets.LabelWrapped(ui, left+"  |  "+right, true)
}

func (p *Panel) inScope(k es.Key) bool {
	st := p.d.Settings
	d := st.Desc(k)
	switch p.scopeFilter {
	case 1:
		if p.layer == "" {
			v, now := p.proj[k]
			was, had := p.initial.proj[k]
			return now != had || !es.Equal(v, was)
		}
		old, now := p.initial.work.OverrideBlock(p.layer), p.work.OverrideBlock(p.layer)
		key := d.ID
		var v, w aetext.Value
		var existed, exists bool
		if old != nil {
			v, existed = old.Field(key)
		}
		if now != nil {
			w, exists = now.Field(key)
		}
		return existed != exists || (exists && aetext.FormatValue(v) != aetext.FormatValue(w))
	case 2:
		return p.hasValue(k)
	case 3:
		return d.Flags.Has(es.Restart)
	case 4:
		return st.ProjectLocked(k) || !st.Enabled(k)
	case 5:
		if st.ProjectLocked(k) {
			return true
		}
		for _, issue := range st.Diagnostics() {
			if issue.Subject.Setting == d.ID {
				return true
			}
		}
		return false
	}
	return true
}

// DefaultsPreview reads the same draft as Compare defaults without changing the selected layer.
func (p *Panel) DefaultsPreview(k es.Key) string {
	st := p.d.Settings
	if st == nil || st.Desc(k) == nil || !st.Desc(k).Flags.Has(es.Project) || p.d.Project == nil {
		return ""
	}
	doc, base := p.work, p.proj
	if !p.dirty || doc == nil {
		doc = p.d.Project
		base = st.ProjectSource(doc.Settings)
	}
	var lines []string
	if v, ok := base[k]; ok {
		lines = append(lines, p.layerTitle("")+" · "+st.FormatValue(k, v))
	}
	ids := []string{"desktop", "web"}
	if p.layer != "" && p.layer != "desktop" && p.layer != "web" {
		ids = append(ids, p.layer)
	}
	for _, id := range ids {
		l := defaults.Layer{Project: doc, Store: st, Base: base, ID: id}
		r, err := l.Resolve()
		if err != nil {
			lines = append(lines, p.layerTitle(id)+" · "+err.Error())
			continue
		}
		if from := r.Origins[k]; from != "" && from != "project" {
			label := p.layerTitle(id)
			if from != id {
				label += " (" + p.layerTitle(from) + ")"
			}
			lines = append(lines, label+" · "+st.FormatValue(k, r.Values[k]))
		}
	}
	if p.dirty && len(lines) != 0 {
		lines = append([]string{i18n.Tr("editor.projectsettings.draft_values", "Unapplied defaults")}, lines...)
	}
	return strings.Join(lines, "\n")
}
