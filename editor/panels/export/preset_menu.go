package export

import (
	"strconv"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (p *Panel) presetRow(ui *core.Context) {
	if p.d.Project == nil || p.d.Ask == nil {
		return
	}
	row := field(ui, i18n.Tr("editor.export.preset", "Preset"))
	button := row
	button.W = row.H
	button.X += row.W - button.W
	row.W = max(0, row.W-row.H-4)
	entry := p.current()
	b := entry.Build
	label := b.Name
	if label == "" {
		label = i18n.Tr("editor.export.custom", "Custom")
	} else if b != p.selected {
		label += " *"
	}
	if p.arch != "" {
		label += " · " + p.arch
	}
	if b.Application.GameVersion != "" {
		label += " · " + b.Application.GameVersion
	}
	if b.Application.AppID != "" {
		label += " · " + b.Application.AppID
	}
	if b.MaxBytes > 0 {
		label += " · " + strconv.FormatInt(b.MaxBytes, 10) + " B"
	}
	if b.SinglePackage {
		label += " · " + singlePackageTitle()
	}
	if b.Split {
		label += " · " + i18n.Tr("editor.export.split", "Packages by level")
	}
	if b.Stored {
		label += " · " + i18n.Tr("editor.export.stored", "Uncompressed pak")
	}
	if b.TrimPrefabs {
		label += " · " + i18n.Tr("editor.export.trim_prefabs", "Omit unused prefabs")
	}
	if b.StartMuted {
		label += " · " + i18n.Tr("editor.export.muted", "Start muted")
	}
	pick, more := ui.ID("preset.pick"), ui.ID("preset.options")
	if widgets.ButtonRect(ui, pick, row, widgets.Elide(ui, label, row.W-16)) && p.running == nil {
		ui.OpenPopup(pick, mathx.Vec2{X: row.X, Y: row.Y + row.H})
	}
	widgets.Tooltip(ui, pick, label)
	if widgets.IconButton(ui, more, button, "ui.more", i18n.Tr("editor.export.edit_presets", "Edit build presets")) && p.running == nil {
		ui.OpenPopup(more, mathx.Vec2{X: button.X, Y: button.Y + button.H})
	}
	if ui.BeginPopup(pick, max(row.W, 265)) {
		p.choices(ui, pick)
		ui.EndPopup()
	}
	if ui.BeginPopup(more, 275) {
		p.options(ui)
		ui.EndPopup()
	}
}

func (p *Panel) choices(ui *core.Context, id core.ID) {
	list := p.d.Project.Builds
	if len(list) == 0 && len(p.recent) == 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.export.no_presets", "Use the menu to save these settings."))
	}
	if len(list) > 0 {
		height := ui.Theme.RowHeight
		widgets.VirtualList(ui, core.IDSeq(id, 1), ui.Cursor().Next(height*float32(min(6, len(list)))), len(list), height, &p.presetScroll, func(i int, r mathx.Rect) {
			b := list[i]
			key := core.IDSeq(id, 2+i)
			text := b.Name + " · " + b.Target + " · " + profileNames()[b.Mode]
			if ui.Clicked(key, r) {
				p.choose(state.BuildResult{Build: b, Folder: p.out})
				ui.ClosePopup(id)
			}
			if ui.Hot() == key {
				ui.Rect(r, ui.Theme.WidgetHot)
			}
			ui.TextIn(r, widgets.Elide(ui, text, r.W-8), ui.Theme.Text, core.AlignLeft)
			widgets.Tooltip(ui, key, text)
		})
	}
	if len(p.recent) > 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.export.recent", "Restore a successful build"))
		for i, result := range p.recent {
			b := result.Build
			text := b.Target + " · " + profileNames()[b.Mode]
			if b.Name != "" {
				text = b.Name + " · " + text
			}
			row := ui.Cursor().Next(0)
			key := core.IDSeq(id, 100+i)
			if widgets.ButtonRect(ui, key, row, widgets.Elide(ui, strconv.Itoa(i+1)+". "+text, row.W-12)) {
				p.choose(result)
				ui.ClosePopup(id)
			}
			widgets.Tooltip(ui, key, text+"\n"+result.Folder)
		}
	}
}

func singlePackageTitle() string {
	return i18n.Tr("editor.export.single_package", "One package with catalog")
}

func (p *Panel) options(ui *core.Context) {
	saved := p.selected.ID != ""
	if widgets.MenuItemIcon(ui, i18n.Tr("editor.export.save_preset", "Save preset"), "", "file.save", true, false) {
		p.saveAs(false)
	}
	if widgets.MenuItemIcon(ui, i18n.Tr("editor.export.clone", "Duplicate preset"), "", "edit.duplicate", saved, false) {
		p.saveAs(true)
	}
	if widgets.MenuItemIcon(ui, i18n.Tr("editor.export.remove", "Remove preset"), "", "edit.delete", saved, false) {
		if err := p.store(p.selected, true, p.d.Project.Revision()); err != nil {
			p.msg = err.Error()
		}
	}
	if widgets.MenuItemIcon(ui, i18n.Tr("editor.export.undo", "Undo preset change"), "", "nav.back", p.presets.CanUndo(), false) {
		p.historyStep(p.presets.Undo)
	}
	if widgets.MenuItemIcon(ui, i18n.Tr("editor.export.redo", "Redo preset change"), "", "nav.forward", p.presets.CanRedo(), false) {
		p.historyStep(p.presets.Redo)
	}
	if widgets.MenuItemIcon(ui, i18n.Tr("editor.export.application", "Application"), "…", "file.export", true, false) {
		p.editApplication()
	}
	if widgets.MenuItem(ui, i18n.Tr("editor.export.limit", "Output limit"), strconv.FormatInt(p.limit, 10)+" B", true, false) {
		p.editLimit()
	}
	if widgets.MenuItem(ui, i18n.Tr("editor.export.trim_prefabs", "Omit unused prefabs"), "", true, p.trimPrefabs) {
		p.trimPrefabs = !p.trimPrefabs
		p.resetResult()
	}
	if widgets.MenuItem(ui, i18n.Tr("editor.export.prefab_folders", "Prefab folders"), "…", true, false) {
		p.editPrefabFolders()
	}
	if p.target == "web" && widgets.MenuItem(ui, i18n.Tr("editor.export.muted", "Start muted"), "", true, p.startMuted) {
		p.startMuted = !p.startMuted
		p.resetResult()
	}
	if p.profile == Release && widgets.MenuItem(ui, i18n.Tr("editor.export.split", "Packages by level"), "", true, p.split) {
		p.split, p.singlePackage = !p.split, false
		p.resetResult()
	}
	if p.profile == Release && widgets.MenuItem(ui, singlePackageTitle(), "", true, p.singlePackage) {
		p.singlePackage, p.split = !p.singlePackage, false
		p.resetResult()
	}
	if p.profile == Release && widgets.MenuItem(ui, i18n.Tr("editor.export.stored", "Uncompressed pak"), "", true, p.stored) {
		p.stored = !p.stored
		p.resetResult()
	}
	if p.target != "web" && p.target != "host" {
		for _, arch := range []string{"", "amd64", "arm64"} {
			label := arch
			if label == "" {
				label = i18n.Tr("editor.export.auto_arch", "Host architecture")
			}
			if widgets.MenuItem(ui, label, "", true, p.arch == arch) {
				p.arch = arch
				p.resetResult()
			}
		}
	}
}
