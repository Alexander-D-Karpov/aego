package export

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project"
)

func (p *Panel) editApplication() {
	app := p.application
	inherit := i18n.Tr("editor.export.inherit_scene", "Use project startup scene")
	values := []string{app.GameVersion, app.AppID, app.Icon, app.MainScene}
	var scenes []string
	names := make(map[string]string)
	if p.d.Scenes != nil {
		scenes = append(scenes, inherit)
		names[inherit] = ""
		if app.MainScene == "" {
			values[3] = inherit
		}
		for id, path := range p.d.Scenes() {
			if id == (ids.AssetID{}) || path == "" || path == inherit {
				continue
			}
			scenes = append(scenes, path)
			names[path] = id.String()
			if app.MainScene == id.String() {
				values[3] = path
			}
		}
		slices.Sort(scenes[1:])
		if _, ok := names[values[3]]; !ok {
			scenes = append(scenes, app.MainScene)
			names[app.MainScene] = app.MainScene
		}
	}
	p.d.Ask(context.Question{
		Title:   i18n.Tr("editor.export.application", "Application"),
		Message: i18n.Tr("editor.export.app_help", "Leave fields empty to inherit project values. A different application ID uses separate player settings and saves."),
		Fields: []string{
			i18n.Tr("editor.export.game_version", "Game version (1.2.3)"),
			i18n.Tr("editor.export.app_id", "Application ID (org.example.game)"),
			i18n.Tr("editor.export.app_icon", "PNG icon path in project"),
			i18n.Tr("editor.export.first_scene", "Startup scene"),
		},
		Values: values, Choices: [][]string{nil, nil, nil, scenes},
		Buttons: []string{i18n.Tr("editor.export.apply", "Apply"), i18n.Tr("editor.export.cancel", "Cancel")},
		Submit: func(v []string) {
			if len(v) != 4 || p.running != nil {
				return
			}
			scene := strings.TrimSpace(v[3])
			if len(scenes) != 0 {
				id, ok := names[v[3]]
				if !ok {
					p.msg = i18n.Tr("editor.export.unknown_scene", "Select an imported scene.")
					return
				}
				scene = id
			}
			next := project.BuildApplication{GameVersion: strings.TrimSpace(v[0]), AppID: strings.TrimSpace(v[1]), Icon: strings.TrimSpace(v[2]), MainScene: scene}
			if err := next.Check(); err != nil {
				p.msg = err.Error()
				return
			}
			p.application = next
			p.resetResult()
		},
	})
}
