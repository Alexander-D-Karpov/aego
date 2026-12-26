package editor

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/assetops"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/engine/i18n"
	presetsrc "go.akarpov.ru/aego/modules/gameui/authoring"
)

func registerCreate(r *ext.Registry) error {
	ed := r.Editor()
	title := i18n.Tr("editor.gameui.new", "Game screen (.aeui)…")
	presets := []string{
		i18n.Tr("editor.gameui.start_button", "Start button"),
		i18n.Tr("editor.gameui.empty", "Empty screen"),
		i18n.Tr("editor.gameui.hud", "Health display"),
		i18n.Tr("editor.gameui.pause", "Pause menu"),
		i18n.Tr("editor.gameui.settings", "Volume controls"),
		i18n.Tr("editor.gameui.confirm", "Confirmation dialog"),
		i18n.Tr("editor.gameui.profile", "Player settings"), i18n.Tr("editor.gameui.controls", "Remap controls"),
	}
	ask := func(dir string) error {
		docs, pl := ed.Docs, ed.Pipeline
		if docs == nil || pl == nil || ed.CreateAsset == nil || docs.InPlay() {
			return fmt.Errorf("%s", i18n.Tr("editor.gameui.need_project", "Open a project in edit mode first."))
		}
		ed.Ask(context.Question{
			Title: title, Fields: []string{i18n.Tr("editor.art.source_path", "Source path"), i18n.Tr("editor.gameui.preset", "Preset")}, Values: []string{assetops.UniqueFile(ed, dir, "screen", ".aeui"), presets[0]}, Choices: [][]string{nil, presets},
			Buttons: []string{i18n.Tr("editor.art.create", "Create"), i18n.Tr("editor.art.cancel", "Cancel")},
			Submit: func(values []string) {
				if len(values) != 2 || ed.Docs != docs || ed.Pipeline != pl || docs.InPlay() || ed.CreateAsset == nil {
					return
				}
				rel := strings.TrimSpace(values[0])
				if path.Ext(rel) != ".aeui" {
					ed.Notify(context.LevelError, i18n.Tr("editor.gameui.extension", "Choose a path ending in .aeui."))
					return
				}
				data, err := presetsrc.Preset(slices.Index(presets, values[1]))
				if err == nil {
					var id ids.AssetID
					id, err = ed.CreateAsset(rel, data)
					if err == nil {
						_, err = ed.OpenAsset(id)
					}
				}
				if err != nil {
					ed.Notify(context.LevelError, err.Error())
				}
			},
		})
		return nil
	}
	return r.CreateAction(context.CreateAction{Key: "gameui.screen", Name: title, Category: "Files", Icon: "file.screen", RunInFolder: ask, Run: func(ids.NodeID) error { return ask(ed.AssetCreateDirectory("assets")) }})
}
