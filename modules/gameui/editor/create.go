package editor

import (
	_ "embed"
	"fmt"
	"path"
	"slices"
	"strings"

	"aego/core/ids"
	"aego/editor/core/assetops"
	"aego/editor/core/context"
	"aego/editor/ext"
	"aego/engine/i18n"
	"aego/format/uidoc"
)

//go:embed templates/profile.aeui
var preferences []byte

//go:embed templates/controls.aeui
var controls []byte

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
				data, err := screenPreset(slices.Index(presets, values[1]))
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

func screenPreset(preset int) ([]byte, error) {
	if preset == 0 {
		return starter()
	}
	if preset == 6 || preset == 7 {
		data := preferences
		if preset == 7 {
			data = controls
		}
		doc, err := uidoc.Parse(data, "preferences.aeui")
		if err != nil {
			return nil, err
		}
		doc, err = doc.Instantiate()
		if err != nil {
			return nil, err
		}
		return doc.Text(), nil
	}
	if preset < 1 || preset > 5 {
		return nil, fmt.Errorf("invalid screen preset")
	}
	root := ids.NewNodeID()
	var elements []string
	var children []string
	add := func(kind, name, fields string, inside bool) string {
		id := "node(\"" + ids.NewNodeID().String() + "\")"
		if !inside {
			children = append(children, id)
		}
		elements = append(elements, fmt.Sprintf("%s %q version=1 id=%s { %s }", kind, name, id, fields))
		return id
	}
	switch preset {
	case 2:
		add("label", "Health", `rect=[32,28,240,32] bindings=[{source=component path="gameplay.Health.current" target=text format="HP  {value}" optional=true fallback="HP"}]`, false)
		add("progress", "HP", `rect=[32,68,240,14] range=[0,100] value=75 bindings=[{source=component path="gameplay.Health.max" target=max optional=true fallback=100},{source=component path="gameplay.Health.current" target=value optional=true fallback=75}]`, false)
	case 3, 4, 5:
		var inner []string
		heading, open := "Paused", "Pause"
		modal := "pause=true menu=true"
		switch preset {
		case 3:
			inner = append(inner, add("button", "Resume", `rect=[60,112,240,48] text="Resume" close=true initialFocus=true`, true))
		case 4:
			heading, open, modal = "Music", "Volume", ""
			inner = append(inner, add("slider", "Music", `rect=[24,72,312,44] range=[0,1] step=0.05 bindings=[{source=setting path="audio.bus.music.volume" target=value mode=commit}]`, true),
				add("button", "Apply", `rect=[24,138,144,44] text="Apply" settingsAction=apply close=true`, true),
				add("button", "Cancel", `rect=[192,138,144,44] text="Cancel" settingsAction=cancel close=true`, true))
		case 5:
			heading, open, modal = "Continue?", "Continue", ""
			inner = append(inner, add("button", "Cancel", `rect=[24,110,144,44] text="Cancel" initialFocus=true close=true`, true),
				add("button", "Confirm", `rect=[192,110,144,44] text="Confirm" action="confirm" close=true`, true))
		}
		inner = append(inner, add("label", "Title", fmt.Sprintf("rect=[16,16,328,44] text=%q fontSize=24", heading), true))
		dialog := add("dialog", heading, fmt.Sprintf("anchors=[0.5,0.5,0.5,0.5] pivot=[0.5,0.5] rect=[0,0,360,210] duration=0.15 %s children=[%s]", modal, strings.Join(inner, ",")), false)
		add("button", open, fmt.Sprintf("anchors=[1,0,1,0] pivot=[1,0] rect=[-32,32,160,48] text=%q target=%s", open, dialog), false)
	}
	src := fmt.Sprintf("ui version=1 { size=[1280,720] root=node(%q) panel \"Screen\" version=1 id=node(%q) { children=[%s] }\n%s\n}", root.String(), root.String(), strings.Join(children, ","), strings.Join(elements, "\n"))
	d, err := uidoc.Parse([]byte(src), "screen.aeui")
	if err != nil {
		return nil, err
	}
	return d.Text(), nil
}
