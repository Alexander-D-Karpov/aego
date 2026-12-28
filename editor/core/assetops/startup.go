package assetops

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project"
)

func SetStartup(ctx *context.Editor, id ids.AssetID, rel string) {
	if ctx.Project == nil {
		return
	}
	if err := project.ChangeMainScene(ctx.Project, ctx.Project.MainScene, id); err != nil {
		ctx.Notify(context.LevelError, err.Error())
		return
	}
	ctx.Notify(context.LevelInfo, i18n.Note("editor.assetops.startup_scene_rel", "Startup scene: {rel}", i18n.Str("rel", rel)))
}
