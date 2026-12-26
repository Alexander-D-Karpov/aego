package context

import (
	"math"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/shape"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/scene"
)

func (e *Editor) AddContext(s *scene.Scene, h scene.NodeHandle) module.AddContext {
	return module.AddContext{Scene: s, Node: h, Visual: func() (mathx.Rect, bool) {
		sh, ok := shape.Set{Reg: e.Shapes, Res: s.Resolver()}.Of(s, h)
		if !ok || sh.Kind != shape.Rect || sh.Order == math.MinInt32 {
			return mathx.Rect{}, false
		}
		return sh.Local, true
	}}
}

func (e *Editor) OnAdd(td *schema.TypeDescriptor) func(*scene.Scene, scene.NodeHandle) {
	if !module.HasOnAdd(td) {
		return nil
	}
	return func(s *scene.Scene, h scene.NodeHandle) {
		module.RunOnAdd(e.AddContext(s, h), td)
	}
}

func (e *Editor) RunOnAdd(s *scene.Scene, h scene.NodeHandle) {
	reg := s.Registry()
	var list []*schema.TypeDescriptor
	s.ComponentsOf(h, func(t schema.TypeID) {
		if td, ok := reg.ByID(t); ok && module.HasOnAdd(td) {
			list = append(list, td)
		}
	})
	for _, td := range list {
		module.RunOnAdd(e.AddContext(s, h), td)
	}
}
