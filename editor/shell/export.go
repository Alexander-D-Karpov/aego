package shell

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	core "go.akarpov.ru/aego/editor/core/health"
	exportpanel "go.akarpov.ru/aego/editor/panels/export"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/problems"
)

const CommandExport = "file.export"

func (a *App) buildInfo(id ids.AssetID) string {
	if a.exportP == nil {
		return ""
	}
	return a.exportP.AssetHint(id)
}

func (a *App) showExportAsset(id ids.AssetID) {
	if a.exportP == nil {
		return
	}
	if !a.exportP.FocusAsset(id) {
		a.ctx.Notify(context.LevelInfo, i18n.Note("editor.export.asset_absent", "No build report entry for this asset. Export the current project to check what is included."))
	}
	a.ws.Focus(exportpanel.ID)
}

func (a *App) exportScenes() map[ids.AssetID]string {
	scenes := make(map[ids.AssetID]string)
	if a.ctx.Loader != nil && a.ctx.Loader.Index() != nil {
		a.ctx.Loader.Index().Each(func(e *asset.Entry) {
			if e.Kind == asset.ArtScene && !e.Missing {
				scenes[e.ID] = e.Source
			}
		})
	}
	return scenes
}

func (a *App) initExport() error {
	x := a.opt.Exporter
	if x == nil {
		return nil
	}
	a.exportP = exportpanel.New(exportpanel.Deps{Project: a.ctx.Project, Scenes: a.exportScenes, Ask: a.ctx.Ask, Review: a.reviewWorkingSources, Nav: a.ctx, ShowReferences: a.ctx.FindAssetUses, Exporter: x, Tasks: a.tasks, PickFolder: a.pickFolder})
	return a.ctx.Commands.Register(command.Desc{
		ID: CommandExport, Name: "Export…", Category: "File", Order: 820, Icon: "file.export",
		Run: func() error {
			a.ws.Show(exportpanel.ID)
			return nil
		},
	})
}

func (a *App) exportWork() func() []core.Item {
	x := a.opt.Exporter
	if x == nil {
		return nil
	}
	prep := x.Prepare()
	return func() []core.Item {
		var out []core.Item
		for _, d := range x.Check(prep, exportpanel.Release) {
			switch d.Severity {
			case problems.Error:
				out = append(out, core.Item{Code: d.Code, Title: i18n.Tr("editor.shell.blocks_a_release_export_message", "Blocks a release export: {message}", i18n.Str("message", d.Message)), Severity: core.Error})
			case problems.Warning:
				out = append(out, core.Item{Code: d.Code, Title: i18n.Tr("editor.shell.export_message", "Export: {message}", i18n.Str("message", d.Message)), Severity: core.Warning})
			}
		}
		return out
	}
}

func (a *App) reviewWorkingSources(ready func(map[string]bool)) {
	docs := a.ctx.Docs
	names := docs.DirtyPaths()
	if len(names) == 0 {
		ready(nil)
		return
	}
	current := docs.GuardSaveAll()
	a.ctx.Ask(context.Question{
		Title:      i18n.Tr("editor.export.unsaved", "Unsaved project files"),
		Message:    strings.Join(names, "\n"),
		Buttons:    []string{i18n.Tr("editor.gameui.save_export", "Save changes and export"), i18n.Tr("editor.gameui.saved_only", "Export saved versions"), i18n.Tr("editor.art.cancel", "Cancel")},
		SafeChoice: true,
		Then: func(choice int) {
			if a.ctx.Docs != docs || choice < 0 || choice > 1 {
				return
			}
			if !current() || !slices.Equal(names, docs.DirtyPaths()) {
				a.ctx.Notify(context.LevelError, i18n.Tr("editor.export.changed", "The open files changed. Review them before exporting again."))
				return
			}
			if choice == 0 {
				if err := a.saveAll(); err != nil {
					a.ctx.Notify(context.LevelError, err.Error())
					return
				}
				ready(nil)
				return
			}
			paths := map[string]bool{}
			for _, name := range names {
				paths[name] = true
			}
			ready(paths)
		},
	})
}
