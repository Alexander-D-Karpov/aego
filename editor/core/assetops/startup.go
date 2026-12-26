package assetops

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
)

func SetStartup(ctx *context.Editor, id ids.AssetID, rel string) {
	if ctx.Project == nil {
		return
	}
	prev := ctx.Project.MainScene
	ctx.Project.MainScene = id
	if err := ctx.Project.Save(); err != nil {
		ctx.Project.MainScene = prev
		ctx.Notify(context.LevelError, err.Error())
		return
	}
	ctx.Notify(context.LevelInfo, i18n.Note("editor.assetops.startup_scene_rel", "Startup scene: {rel}", i18n.Str("rel", rel)))
}
