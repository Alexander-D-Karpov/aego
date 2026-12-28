package projectsettings

import (
	"strings"

	"go.akarpov.ru/aego/engine/i18n"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type group struct {
	id            string
	title         i18n.Text
	icon, aliases string
}

func groups() []group {
	return []group{
		{"project", i18n.T("editor.projectsettings.group_project", "General"), "cat.engine", "game startup launch проект запуск сцена"},
		{"group/display", i18n.T("editor.projectsettings.group_display", "Display"), "panel.game", "window dpi vsync кадры окно"},
		{"group/quality", i18n.T("editor.projectsettings.group_quality", "Quality"), "cat.rendering", "graphics shadows графика тени"},
		{"group/input", i18n.T("editor.projectsettings.group_input", "Input"), "panel.input_devices", "bindings gamepad controls раскладка геймпад"},
		{"group/audio", i18n.T("editor.projectsettings.group_audio", "Audio"), "cat.audio", "sound mixer volume микшер громкость"},
		{"group/localization", i18n.T("editor.projectsettings.group_localization", "Localization"), "file.table", "language locale язык переводы"},
		{"group/accessibility", i18n.T("editor.projectsettings.group_accessibility", "Accessibility"), "cat.game", "subtitles contrast субтитры контраст"},
		{"group/simulation", i18n.T("editor.projectsettings.group_simulation", "Simulation"), "cat.transform", "tick fixed clock частота шаг время"},
		{"group/navigation", i18n.T("editor.projectsettings.group_navigation", "Navigation"), "panel.debug_draw", "nav mesh path путь агенты"},
		{"group/network", i18n.T("editor.projectsettings.group_network", "Networking"), "cat.node", "multiplayer сеть"},
		{"group/persistence", i18n.T("editor.projectsettings.group_persistence", "Persistence"), "panel.saves", "save load сохранение слоты"},
		{"group/resources", i18n.T("editor.projectsettings.group_resources", "Resources"), "panel.assets", "assets import cache кэш импорт"},
		{"group/export", i18n.T("editor.projectsettings.group_export", "Export"), "file.export", "build package сборка пакет"},
		{"group/integrations", i18n.T("editor.projectsettings.group_integrations", "Integrations"), "cat.scripts", "extensions native плагины модули"},
		{"group/diagnostics", i18n.T("editor.projectsettings.group_diagnostics", "Diagnostics"), "panel.crashes", "crash logs debug отладка логи"},
	}
}

func (g group) keywords() string {
	return strings.Join([]string{g.id, g.title.In("en"), g.title.In("ru"), g.aliases}, " ")
}

func (g group) includes(d *es.Desc) bool {
	if d.Flags.Has(es.Accessibility) && g.id == "group/accessibility" {
		return true
	}
	switch d.Category {
	case es.CategoryDisplay:
		return g.id == "group/display"
	case es.CategoryGraphics:
		return g.id == "group/quality"
	case es.CategoryLanguage:
		return g.id == "group/localization"
	case es.CategoryAudio:
		return g.id == "group/audio"
	case es.CategoryInput:
		return g.id == "group/input"
	case es.CategoryAccessibility:
		return g.id == "group/accessibility"
	}
	return g.id == "group/integrations"
}

func (p *Panel) organize(details []page) []page {
	topics := groups()
	for i, pg := range details {
		found := false
		for j, g := range topics {
			if g.id == pg.group {
				if pg.groupLabel.En != "" {
					topics[j].title = pg.groupLabel
				}
				found = true
				break
			}
		}
		if !found {
			details[i].group = "group/integrations"
		}
		details[i].icon = "cat.settings"
	}
	out := make([]page, 0, len(topics)+len(details)+1)
	for _, g := range topics {
		out = append(out, page{id: g.id, topic: &g, title: g.title.String(), icon: g.icon, settings: func(ui *core.Context) bool { return p.drawGroup(ui, g, details) }})
	}
	if p.d.Settings != nil {
		out = append(out, page{id: "registry", title: i18n.Tr("editor.projectsettings.page_registry", "Settings Registry"), icon: "panel.table", settings: p.drawRegistry})
	}
	return append(out, details...)
}

// Keep the selected provider reachable without repeating every module in the main list.
func (p *Panel) navigation(pages []page) []page {
	// In the registry the sidebar jumps to individual owners. Project returns to the full section list.
	if p.page == "registry" {
		nav := []page{{id: "project", title: i18n.Tr("editor.projectsettings.page_project", "Project")}}
		var registry page
		for _, pg := range pages {
			if pg.id == "registry" {
				registry = pg
			}
			if pg.group != "" {
				pg.icon = ""
				nav = append(nav, pg)
			}
		}
		registry.icon = ""
		return append(nav, registry)
	}
	var nav []page
	for _, pg := range pages {
		if pg.group == "" || p.page == pg.id {
			nav = append(nav, pg)
		}
	}
	return nav
}

func (p *Panel) drawGroup(ui *core.Context, g group, details []page) bool {
	changed, available := false, false
	switch g.id {
	case "project":
		changed = p.drawProject(ui, p.work)
		available = true
	case "group/display":
		changed = drawWindow(ui, p.work)
		available = true
	case "group/persistence":
		widgets.LabelWrapped(ui, p.work.Module, true)
		available = true
		if p.d.Settings != nil {
			p.profiles.draw(ui, p.work.Root, p.d.Settings)
		}
	}
	for _, pg := range details {
		if pg.group != g.id || pg.section == "" {
			continue
		}
		ui.PushID(pg.id)
		if widgets.Button(ui, pg.title) {
			p.FocusRef(Ref{Page: pg.id})
		}
		ui.PopID()
		available = true
	}
	if p.d.ShowTool != nil && p.d.Tools != nil {
		for _, tool := range p.d.Tools(g.id) {
			ui.PushID(tool.ID())
			if widgets.Button(ui, tool.Title()) {
				p.d.ShowTool(tool.ID())
			}
			ui.PopID()
			available = true
		}
	}
	defaults := false
	if p.d.Settings != nil {
		p.d.Settings.Each(func(k es.Key, d *es.Desc) {
			if d.Flags.Has(es.Project) && g.includes(d) {
				defaults = true
			}
		})
	}
	if defaults {
		if available {
			widgets.Separator(ui)
		}
		changed = p.drawValues(ui, g.includes) || changed
		available = true
	}
	if p.d.Manifest != nil && (g.id == "project" || g.id == "group/integrations") {
		first := true
		for _, m := range p.d.Manifest.Modules {
			if m.Builtin && g.id != "project" {
				continue
			}
			if first {
				widgets.Separator(ui)
				widgets.Label(ui, i18n.Tr("editor.projectsettings.dependencies", "Modules and dependencies"))
				first = false
			}
			text := m.ID + " " + m.Version
			if len(m.Requires) > 0 {
				text += " → " + strings.Join(m.Requires, ", ")
			}
			widgets.LabelWrapped(ui, text, false)
			available = true
		}
	}
	if !available {
		why := i18n.Tr("editor.projectsettings.need_owner", "Enable a module that provides project settings for {group}.", i18n.Str("group", g.title.String()))
		if g.id == "group/network" {
			why = i18n.Tr("editor.projectsettings.network_provider", "Enable a networking extension to configure this section.")
		}
		widgets.LabelWrapped(ui, why, true)
	}
	return changed
}
