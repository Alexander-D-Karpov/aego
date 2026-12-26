package sdk

import "go.akarpov.ru/aego/platform/input"

func InputOf(ctx *Context) *input.State {
	return ctx.Input()
}
