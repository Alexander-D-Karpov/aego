package engine

import "go.akarpov.ru/aego/core/rewind"

type serviceEntry struct {
	id    string
	value any
	codec rewind.Portable
}

func (e *Engine) SetService(id string, v any) {
	e.main.SetService(id, v)
}

func (e *Engine) SetView(id string, v any) {
	e.main.SetView(id, v)
}

func (e *Engine) ServiceAny(id string) (any, bool) {
	return e.main.ServiceAny(id)
}

func (e *Engine) MainWorld() *World {
	return e.main
}

func Service[T any](e *Engine, id string) (T, bool) {
	return ServiceOf[T](e.main, id)
}
