package projectsettings

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/editor/ext/inspect"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/engine/settings/settingsui"
)

type Ref struct {
	Key      string
	Former   []string
	Keywords string
	Label    string
	Detail   string
	Page     string
	Field    string
	Tab      int
}

// projectFields use the keys of the labels drawProject draws, so a search result flashes the field.
func projectFields() []struct {
	path  string
	label i18n.Text
} {
	return []struct {
		path  string
		label i18n.Text
	}{
		{"name", i18n.T("editor.projectsettings.name", "Name")},
		{"module", i18n.T("editor.projectsettings.module", "Module")},
		{"mainScene", i18n.T("editor.projectsettings.startup_scene", "Startup Scene")},
		{"defaultSpace", i18n.T("editor.projectsettings.default_space", "Default Space")},
		{"window.width", i18n.T("editor.projectsettings.width", "Width")},
		{"window.height", i18n.T("editor.projectsettings.height", "Height")},
		{"window.title", i18n.T("editor.projectsettings.game_title", "Title")},
		{"window.directTouch", i18n.T("editor.projectsettings.direct_touch", "Web touch without virtual gamepad")},
		{"window.allowRecording", i18n.T("editor.projectsettings.recording", "Allow local game recording")},
		{"gameVersion", i18n.T("editor.projectsettings.game_version", "Game version")},
	}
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
	for _, page := range pages {
		if g := page.topic; g != nil {
			appendRef(page.title, "", g.id, 0, "")
			out[len(out)-1].Keywords = g.keywords()
		}
	}
	for _, f := range projectFields() {
		where := "project"
		if strings.HasPrefix(f.path, "window.") {
			where = "group/display"
		}
		add(f.label.String(), where, 0, "")
		out[len(out)-1].Key = f.path
		out[len(out)-1].Keywords = strings.Join([]string{f.path, f.label.In("en"), f.label.In("ru")}, " ")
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
			out[len(out)-1].Keywords = strings.Join([]string{sec.ID, k.In("en"), k.In("ru")}, " ")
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
			ref := &out[len(out)-1]
			ref.Key = sec.ID + "." + fd.Name
			for _, head := range sec.Heads() {
				if head != sec.ID {
					ref.Former = append(ref.Former, head+"."+fd.Name)
				}
				for _, name := range fd.Former {
					ref.Former = append(ref.Former, head+"."+name)
				}
			}
			ref.Keywords = strings.Join(append([]string{ref.Key}, ref.Former...), " ")
		}
	}
	if st := p.d.Settings; st != nil {
		note := i18n.Tr("editor.projectsettings.default_for_players", "default for players")
		st.Each(func(k es.Key, d *es.Desc) {
			label := d.Text()
			keywords := strings.Join([]string{d.ID, d.TextIn("en"), d.TextIn("ru"), strings.Join(d.Former, " "), strings.Join(d.Keywords, " ")}, " ")
			if !d.Flags.Has(es.Project) {
				add(label, "registry", 0, i18n.Tr("editor.projectsettings.player_setting", "player setting {id}", i18n.Str("id", d.ID)))
				out[len(out)-1].Key = d.ID
				out[len(out)-1].Former = d.Former
				out[len(out)-1].Keywords = keywords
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
			out[len(out)-1].Key = d.ID
			out[len(out)-1].Former = d.Former
			out[len(out)-1].Keywords = keywords
		})
	}
	return out
}

func (p *Panel) FocusRef(r Ref) {
	p.Focus(r.Page, r.Field)
	p.selectedKey = r.Key
	p.scopeFilter = 0
	p.tab[r.Page] = r.Tab
}

func (p *Panel) HelpKey() string {
	if p.hoverKey != "" {
		return p.hoverKey
	}
	return p.selectedKey
}

func (p *Panel) FocusSetting(id string) bool {
	if id == "" {
		return false
	}
	refs := p.Index()
	match := slices.IndexFunc(refs, func(r Ref) bool { return r.Key == id })
	if match < 0 {
		match = slices.IndexFunc(refs, func(r Ref) bool { return slices.Contains(r.Former, id) })
	}
	if match < 0 {
		return false
	}
	p.layer = ""
	p.FocusRef(refs[match])
	return true
}
