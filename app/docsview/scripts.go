//go:build aego_editor

package docsview

import (
	playmods "go.akarpov.ru/aego/app/assembly/playground"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/bytecode"
	scriptruntime "go.akarpov.ru/aego/script/runtime"
)

type scriptHost struct {
	onComponentCall func(scene.NodeHandle, string)
	reg             *bind.Registry
	types           *scene.Types
	man             *module.Manifest
	log             *log.Logger
	mods            []*bytecode.Module
}

// use makes mods the scripts of the next scene and publishes their types, so the scene keeps their fields.
func (h *scriptHost) use(mods []*bytecode.Module) error {
	if err := scriptruntime.Publish(h.types.Schema(), mods, h.reg.Surface()); err != nil {
		return err
	}
	h.mods = mods
	return nil
}

func (h *scriptHost) Errors() int {
	return 0
}

func (h *scriptHost) Attach(w *engine.World, s *scene.Scene) (func(), error) {
	rt := scriptruntime.New(scriptruntime.Options{Bindings: h.reg, OnComponentCall: h.onComponentCall, Schema: h.types.Schema(), Log: h.log, VM: playmods.SandboxVM()})
	if err := rt.Link(h.mods); err != nil {
		rt.Close()
		return nil, err
	}
	w.SetService(scriptruntime.ServiceID, rt)
	if err := rt.Instantiate(s); err != nil {
		w.RemoveService(scriptruntime.ServiceID)
		rt.Close()
		return nil, err
	}
	detach, err := h.man.Attach(&module.AttachContext{World: w, Scene: s, Log: h.log, Editor: true, Play: true})
	if err != nil {
		w.RemoveService(scriptruntime.ServiceID)
		rt.Close()
		return nil, err
	}
	return func() {
		detach()
		w.RemoveService(scriptruntime.ServiceID)
		rt.Close()
	}, nil
}

func (h *scriptHost) Problems() ([]context.ScriptProblem, uint64) {
	return nil, 0
}

func (h *scriptHost) Stats() (context.ScriptStats, bool) {
	return context.ScriptStats{}, false
}

func (h *scriptHost) Status() (uint64, bool) {
	return 0, false
}

func (h *scriptHost) Watch(*engine.World, scene.NodeHandle, string, string, int) (string, float64, bool, bool) {
	return "", 0, false, false
}

var _ context.ScriptHost = (*scriptHost)(nil)
