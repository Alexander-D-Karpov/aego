package sdk

import (
	"go.akarpov.ru/aego/contracts/debugdraw"
	"go.akarpov.ru/aego/engine"
)

type (
	DebugDraw     = debugdraw.Draw
	DebugStyle    = debugdraw.Style
	DebugLifetime = debugdraw.Lifetime
)

func Debug(ctx *Context) (DebugDraw, bool) {
	if ctx == nil || ctx.World == nil {
		return nil, false
	}
	return engine.ServiceOf[debugdraw.Draw](ctx.World, debugdraw.ServiceID)
}
