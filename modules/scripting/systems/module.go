package systems

import (
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	scriptstdlib "go.akarpov.ru/aego/modules/scripting/stdlib"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/runtime"
	"go.akarpov.ru/aego/script/stdlib"
)

const (
	SystemSwap               = "script.swap"
	SystemFixed              = "script.fixed"
	SystemUpdate             = "script.update"
	SystemUpdateAlways       = "script.update_always"
	SystemUpdatePaused       = "script.update_paused"
	SystemCoroutines         = "script.coroutines"
	SystemCoroutinesUnscaled = "script.coroutines_unscaled"
	SystemEventsFixed        = "script.events_fixed"
	SystemEvents             = "script.events"
)

type Module struct{}

func New() *Module {
	return &Module{}
}

func (*Module) Info() engine.ModuleInfo {
	return engine.ModuleInfo{ID: "engine.script", Version: "1"}
}

func (*Module) Register(reg *engine.Registry) error {
	sys := reg.Systems()
	for _, d := range []engine.SystemDesc{
		{ID: SystemSwap, Phase: engine.PhaseFrameBegin, Scope: engine.ScopePlay, System: swapSystem{}},
		{ID: SystemFixed, Phase: engine.PhasePrePhysics, Scope: engine.ScopePlay, System: fixedSystem{}},
		{ID: SystemEventsFixed, Phase: engine.PhasePostPhysics, Scope: engine.ScopePlay, System: eventsSystem{}},
		{ID: SystemUpdate, Phase: engine.PhaseUpdate, Scope: engine.ScopePlay, System: updateSystem{}},
		{ID: SystemUpdateAlways, Phase: engine.PhaseUpdate, Scope: engine.ScopePlay, Pause: engine.PauseAlways, After: []string{SystemUpdate}, System: alwaysSystem{}},
		{ID: SystemUpdatePaused, Phase: engine.PhaseUpdate, Scope: engine.ScopePlay, Pause: engine.PauseWhenPaused, After: []string{SystemUpdate}, System: pausedSystem{}},
		{ID: SystemCoroutines, Phase: engine.PhaseUpdate, Scope: engine.ScopePlay, After: []string{SystemUpdate}, System: coroutineSystem{}},
		{ID: SystemCoroutinesUnscaled, Phase: engine.PhaseUpdate, Scope: engine.ScopePlay, Pause: engine.PauseAlways, After: []string{SystemCoroutines, SystemUpdateAlways}, System: unscaledSystem{}},
		{ID: SystemEvents, Phase: engine.PhasePostUpdate, Scope: engine.ScopePlay, System: eventsSystem{}},
	} {
		if err := sys.Register(d); err != nil {
			return err
		}
	}
	return nil
}

type swapSystem struct{}

func (swapSystem) Run(ctx *engine.Context) {
	if rt := runtimeOf(ctx); rt != nil {
		rt.RunDeferred()
	}
}

func runtimeOf(ctx *engine.Context) *runtime.Runtime {
	rt, _ := engine.ServiceOf[*runtime.Runtime](ctx.World, runtime.ServiceID)
	return rt
}

type fixedSystem struct{}

func (fixedSystem) Run(ctx *engine.Context) {
	if rt := runtimeOf(ctx); rt != nil {
		rt.FixedUpdate(ctx)
	}
}

type updateSystem struct{}

func (updateSystem) Run(ctx *engine.Context) {
	if rt := runtimeOf(ctx); rt != nil {
		rt.Update(ctx)
	}
}

func Bindings(opt stdlib.Options) *bind.Registry {
	r := bind.New()
	scriptstdlib.Install(r, opt)
	return r
}

func Freeze(r *bind.Registry, sr *schema.Registry) error {
	runtime.BindComponents(r, sr)
	return r.Freeze()
}

type coroutineSystem struct{}

func (coroutineSystem) Run(ctx *engine.Context) {
	if rt := runtimeOf(ctx); rt != nil {
		rt.Coroutines(ctx)
	}
}

type alwaysSystem struct{}

func (alwaysSystem) Run(ctx *engine.Context) {
	if rt := runtimeOf(ctx); rt != nil {
		rt.UpdateAlways(ctx)
	}
}

type pausedSystem struct{}

func (pausedSystem) Run(ctx *engine.Context) {
	if rt := runtimeOf(ctx); rt != nil {
		rt.UpdatePaused(ctx)
	}
}

type unscaledSystem struct{}

func (unscaledSystem) Run(ctx *engine.Context) {
	if rt := runtimeOf(ctx); rt != nil {
		rt.CoroutinesUnscaled(ctx)
	}
}
