package sdk

import (
	"go.akarpov.ru/aego/modules/spawn"
	"go.akarpov.ru/aego/scene"
)

type (
	Spawner = spawn.Service
	Tags    = scene.Tags
)

func SpawnerOf(ctx *Context) *Spawner {
	if ctx == nil {
		return nil
	}
	return spawn.Of(ctx.World)
}
