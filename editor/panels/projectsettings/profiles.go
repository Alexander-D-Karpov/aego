package projectsettings

import (
	"strings"

	local "go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type profileTools struct {
	open         bool
	profiles     *local.PlayerProfiles
	selected     int
	name, status string
	draft        *settings.Draft
}

func (p *profileTools) preview(st *settings.Store, data []byte) {
	d, err := st.ImportPreferences(data)
	p.draft = nil
	p.status = ""
	if err != nil {
		p.status = i18n.Tr("editor.projectsettings.bad_import", "Check the profile format, version and enabled modules.")
	} else if !d.Dirty() {
		p.status = i18n.Tr("editor.projectsettings.same_profile", "The player already has these settings.")
	} else {
		p.draft = d
	}
}

func (p *profileTools) draw(ui *core.Context, root string, st *settings.Store) {
	if widgets.Checkbox(ui, i18n.Tr("editor.projectsettings.profile_tools", "Player profiles"), &p.open) {
		*p = profileTools{open: p.open}
	}
	if !p.open {
		return
	}
	if p.profiles == nil {
		list, err := local.LoadPlayerProfiles(root)
		if err != nil {
			widgets.LabelWrapped(ui, i18n.Tr("editor.projectsettings.profile_unreadable", "Cannot open local profiles."), true)
			return
		}
		p.profiles = list
	}
	widgets.LabelWrapped(ui, i18n.Tr("editor.projectsettings.profile_scope", "Only explicit player choices for accessibility, volume, UI scale and frame limit are shared. Project defaults stay unchanged."), true)
	if p.status != "" {
		widgets.LabelWrapped(ui, p.status, true)
	}
	if d := p.draft; d != nil {
		st.Each(func(k settings.Key, desc *settings.Desc) {
			if !d.Changed(k) {
				return
			}
			before := st.Base(k)
			if v, ok := st.UserValue(k); ok {
				before = v
			}
			widgets.LabelWrapped(ui, desc.Text()+" · "+st.FormatValue(k, before)+" → "+st.FormatValue(k, d.Value(k)), false)
		})
		if d.Stale() {
			widgets.LabelWrapped(ui, i18n.Tr("editor.projectsettings.import_again", "Settings changed. Preview the profile again."), true)
		} else if widgets.Button(ui, i18n.Tr("editor.projectsettings.merge_player", "Apply to player")) {
			if err := d.Apply(); err != nil {
				p.status = err.Error()
			} else {
				p.status = i18n.Tr("editor.projectsettings.profile_applied", "Player settings updated.")
				p.draft = nil
			}
		}
		if widgets.Button(ui, i18n.Tr("editor.projectsettings.cancel_import", "Cancel import")) {
			p.draft = nil
			p.status = ""
		}
		return
	}
	data, err := st.ExportPreferences()
	if ui.Clipboard != nil {
		if err == nil && widgets.Button(ui, i18n.Tr("editor.projectsettings.export_player", "Copy player profile")) {
			ui.Clipboard.SetText(string(data))
			p.status = i18n.Tr("editor.projectsettings.copied_player", "Profile copied.")
		}
		if widgets.Button(ui, i18n.Tr("editor.projectsettings.import_player", "Preview from clipboard")) {
			text := ui.Clipboard.Text()
			if len(text) > settings.MaxPreferences {
				text = ""
			}
			p.preview(st, []byte(text))
		}
	}
	names := p.profiles.Names()
	if len(names) > 0 {
		widgets.Combo(ui, ui.ID("profiles"), widgets.Field(ui, i18n.Tr("editor.projectsettings.local_profile", "Local copy")), &p.selected, names, false)
		if widgets.Button(ui, i18n.Tr("editor.projectsettings.read_profile", "Preview local copy")) {
			p.preview(st, p.profiles.Data(p.selected))
		}
	}
	if len(names) == 0 && err != nil {
		widgets.LabelWrapped(ui, i18n.Tr("editor.projectsettings.profile_empty", "Change a portable setting in the game to create a copy."), true)
		return
	}
	widgets.Label(ui, i18n.Tr("editor.projectsettings.profile_name", "New profile name"))
	widgets.TextField(ui, ui.ID("profileName"), &p.name)
	name := strings.TrimSpace(p.name)
	if name == "" {
		return
	}
	write := func(err error, index int) {
		if err != nil {
			p.status = i18n.Tr("editor.projectsettings.profile_failed", "Check the name and reopen the profile list before retrying.")
			return
		}
		p.selected, p.status, p.name = index, "", ""
	}
	if err == nil && widgets.Button(ui, i18n.Tr("editor.projectsettings.store_profile", "Save current as copy")) {
		write(p.profiles.Add(name, data), len(names))
	}
	if len(names) > 0 {
		if widgets.Button(ui, i18n.Tr("editor.projectsettings.clone_profile", "Duplicate local copy")) {
			write(p.profiles.Add(name, p.profiles.Data(p.selected)), len(names))
		}
		if widgets.Button(ui, i18n.Tr("editor.projectsettings.rename_profile", "Rename local copy")) {
			write(p.profiles.Rename(p.selected, name), p.selected)
		}
	}
}
