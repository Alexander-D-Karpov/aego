package editor

import (
	"fmt"
	"path"
	"strings"

	"aego/core/ids"
	"aego/editor/core/assetops"
	"aego/editor/core/context"
	"aego/editor/ext"
	"aego/engine/i18n"
	"aego/format/uidoc"
)

func starter() ([]byte, error) {
	root, button := ids.NewNodeID(), ids.NewNodeID()
	source := fmt.Sprintf(`ui version=1 {
 root=node("%[1]s")
 size=[1280,720]
 panel "Screen" version=1 id=node("%[1]s") {
  children=[node("%[2]s")]
 }
 button "Start" version=1 id=node("%[2]s") {
  rect=[520,324,240,72]
  text="Start"
  action="start"
 }
}`, root, button)
	d, err := uidoc.Parse([]byte(source), "screen.aeui")
	if err != nil {
		return nil, err
	}
	return d.Text(), nil
}

func registerCreate(r *ext.Registry) error {
	ed := r.Editor()
	title := i18n.Tr("editor.gameui.new", "Game screen (.aeui)…")
	ask := func(dir string) error {
		docs, pl := ed.Docs, ed.Pipeline
		if docs == nil || pl == nil || ed.CreateAsset == nil || docs.InPlay() {
			return fmt.Errorf("%s", i18n.Tr("editor.gameui.need_project", "Open a project in edit mode first."))
		}
		ed.Ask(context.Question{
			Title: title, Fields: []string{i18n.Tr("editor.art.source_path", "Source path")}, Values: []string{assetops.UniqueFile(ed, dir, "screen", ".aeui")},
			Buttons: []string{i18n.Tr("editor.art.create", "Create"), i18n.Tr("editor.art.cancel", "Cancel")},
			Submit: func(values []string) {
				if len(values) != 1 || ed.Docs != docs || ed.Pipeline != pl || docs.InPlay() || ed.CreateAsset == nil {
					return
				}
				rel := strings.TrimSpace(values[0])
				if path.Ext(rel) != ".aeui" {
					ed.Notify(context.LevelError, i18n.Tr("editor.gameui.extension", "Choose a path ending in .aeui."))
					return
				}
				data, err := starter()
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
	return r.CreateAction(context.CreateAction{Key: "gameui.screen", Name: title, Category: i18n.Tr("editor.assets.create_category", "Files"), Icon: "panel.game", RunInFolder: ask, Run: func(ids.NodeID) error { return ask(ed.AssetCreateDirectory("assets")) }})
}
