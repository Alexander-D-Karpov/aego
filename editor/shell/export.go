package shell

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	core "go.akarpov.ru/aego/editor/core/health"
	exportpanel "go.akarpov.ru/aego/editor/panels/export"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/problems"
	"strings"
)

const CommandExport = "file.export"

func (a *App) initExport() error {
	x := a.opt.Exporter
	if x == nil {
		return nil
	}
	a.exportP = exportpanel.New(exportpanel.Deps{Review: a.reviewWorkingScreens, Exporter: x, Tasks: a.tasks, PickFolder: a.pickFolder})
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

func (a *App) reviewWorkingScreens(ready func(map[string]bool)) {
	docs := a.ctx.Docs
	var dirty []*document.AssetDocument
	var revs []uint64
	var names []string
	for _, d := range docs.AssetDocuments() {
		if (d.Kind == asset.ArtDialogue || d.Kind == asset.ArtSequence || d.Kind == asset.ArtUIDocument || d.Kind == asset.ArtLocales) && d.Source != nil && d.Source.Dirty() {
			dirty = append(dirty, d)
			revs = append(revs, d.Source.Code.Rev())
			names = append(names, d.Path)
		}
	}
	if len(dirty) == 0 {
		ready(nil)
		return
	}
	a.ctx.Ask(context.Question{
		Title:      i18n.Tr("editor.gameui.export_dirty", "Unsaved screens, translations or dialogues"),
		Message:    strings.Join(names, "\n"),
		Buttons:    []string{i18n.Tr("editor.gameui.save_export", "Save changes and export"), i18n.Tr("editor.gameui.saved_only", "Export saved versions"), i18n.Tr("editor.art.cancel", "Cancel")},
		SafeChoice: true,
		Then: func(choice int) {
			if a.ctx.Docs != docs || choice < 0 || choice > 1 {
				return
			}
			paths := map[string]bool{}
			for i, d := range dirty {
				if docs.AssetDocument(d.Asset) != d || d.Source == nil || d.Source.Code.Rev() != revs[i] || d.Path != names[i] {
					return
				}
				if choice == 1 {
					paths[d.Path] = true
					continue
				}
				if d.Source.Conflict || d.Source.ReadOnly || d.Binding.PreviewSnapshot == nil {
					a.ctx.Notify(context.LevelError, d.Path)
					return
				}
				if _, _, err := d.Binding.PreviewSnapshot(); err != nil {
					a.ctx.Notify(context.LevelError, err.Error())
					return
				}
			}
			if choice == 0 {
				for _, d := range dirty {
					if err := a.ctx.SaveAsset(d); err != nil {
						a.ctx.Notify(context.LevelError, err.Error())
						return
					}
				}
			}
			ready(paths)
		},
	})
}
