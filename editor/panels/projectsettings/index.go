package projectsettings

import (
	"go.akarpov.ru/aego/editor/ext/inspect"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/engine/settings/settingsui"
)

type Ref struct {
	Label  string
	Detail string
	Page   string
	Field  string
	Tab    int
}

// projectFields use the keys of the labels drawProject draws, so a search result flashes the field.
func projectFields() []string {
	return []string{i18n.Tr("editor.projectsettings.name", "Name"), i18n.Tr("editor.projectsettings.module", "Module"), i18n.Tr("editor.projectsettings.startup_scene", "Startup Scene"), i18n.Tr("editor.projectsettings.default_space", "Default Space"), i18n.Tr("editor.projectsettings.width", "Width"), i18n.Tr("editor.projectsettings.height", "Height"), i18n.Tr("editor.projectsettings.game_title", "Title")}
}

func (p *Panel) Index() []Ref {
	pages := p.pages()
	title := map[string]string{}
	for _, pg := range pages {
		title[pg.id] = pg.title
	}
	var out []Ref
	appendRef := func(label, field, page string, tab int, note string) {
		d := i18n.Tr("editor.projectsettings.title", "Project Settings") + " › " + title[page]
		if note != "" {
			d += " · " + note
		}
		out = append(out, Ref{Label: label, Detail: d, Page: page, Field: field, Tab: tab})
	}
	add := func(label, page string, tab int, note string) {
		appendRef(label, label, page, tab, note)
	}
	for _, f := range projectFields() {
		add(f, "project", 0, "")
	}
	var custom map[string][]i18n.Text
	if p.d.Pages != nil {
		custom = map[string][]i18n.Text{}
		for _, sp := range p.d.Pages() {
			custom[sp.Section] = sp.Keywords
		}
	}
	sectionOf := map[string]string{}
	for _, sec := range p.d.Sections.List() {
		if _, ok := title[sec.ID]; !ok {
			continue
		}
		sectionOf[sec.Owner] = sec.ID
		for _, k := range custom[sec.ID] {
			add(k.String(), sec.ID, 0, "")
		}
		if sec.Type == nil {
			continue
		}
		for i := range sec.Type.Fields {
			fd := &sec.Type.Fields[i]
			if !fd.Flags.Has(schema.FlagEditor) || fd.Hints.Hidden {
				continue
			}
			label := fd.Hints.DisplayName
			if label == "" {
				label = inspect.Humanize(fd.Name)
			}
			add(label, sec.ID, 0, "")
		}
	}
	if st := p.d.Settings; st != nil {
		note := i18n.Tr("editor.projectsettings.default_for_players", "default for players")
		st.Each(func(k es.Key, d *es.Desc) {
			label := d.Text()
			if !d.Flags.Has(es.Project) {
				add(label, "registry", 0, i18n.Tr("editor.projectsettings.player_setting", "player setting {id}", i18n.Str("id", d.ID)))
				return
			}
			field := label
			if v := settingsui.PairedVolume(st, k); v != 0 {
				field = st.Desc(v).Text()
			}
			page, tab := sectionOf[d.Owner], 1
			if page == "" {
				page, tab = "defaults/"+d.Owner, 0
			}
			appendRef(label, field, page, tab, note)
		})
	}
	return out
}

func (p *Panel) FocusRef(r Ref) {
	p.Focus(r.Page, r.Field)
	p.tab[r.Page] = r.Tab
}
