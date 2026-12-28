package input

import (
	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/scene/frame"
)

const (
	ServiceID     = ID + ".service"
	SystemFrame   = ID + ".frame"
	SystemTick    = ID + ".tick"
	SystemTickEnd = ID + ".tick_end"
)

type Module struct {
	cfg   Config
	files Files
	keys  UserKeys
}

func New() *Module {
	return &Module{cfg: Default()}
}

func (*Module) Info() module.Info {
	return module.Info{ID: ID, Version: engine.Version, Builtin: true, DisplayName: "Input", DocsOrder: 20, DocsIcon: "panel.input_devices"}
}

func (m *Module) Register(r *module.Registry) error {
	r.ProjectSection(Section())
	r.SaveSection(ID+".seats", seatSection{m})
	r.System(engine.SystemDesc{ID: SystemFrame, Phase: engine.PhaseInput, Scope: engine.ScopePlay, Pause: engine.PauseAlways, System: frameSystem{}})
	r.System(engine.SystemDesc{ID: SystemTick, Phase: engine.PhaseFixedBegin, Scope: engine.ScopePlay, System: tickSystem{}})
	r.System(engine.SystemDesc{ID: SystemTickEnd, Phase: engine.PhaseFixedEnd, Scope: engine.ScopePlay, System: tickEndSystem{}})
	if r.Bindings() != nil {
		installScript(r.ScriptModule(ScriptModule))
	}
	registerDocs(r)
	return nil
}

func (m *Module) Init(ctx *module.InitContext) error {
	cfg := Default()
	if c, ok := module.SectionValue[Config](ctx.Sections, ID); ok {
		cfg = *c
	}
	cfg = cfg.clone()
	if err := merge(&cfg, ctx.Provided(inputactions.Kind)); err != nil {
		return err
	}
	m.cfg = cfg
	if ctx.Engine != nil {
		m.files = ctx.Engine.VFS()
	}
	if m.cfg.Migrated && ctx.Log != nil {
		ctx.Log.With(log.Engine).Warn("project.aego: input axes were converted to input actions; open Project Settings → Input and save to rewrite the file")
	}
	m.keys = UserKeys{Store: ctx.Settings}
	if ctx.Settings == nil {
		return nil
	}
	if err := m.registerSettings(ctx); err != nil {
		return err
	}
	ctx.Settings.AfterLoad(m.migrateUserFile)
	return nil
}

func (m *Module) AttachWorld(ctx *module.AttachContext) error {
	if !ctx.Play || ctx.World == nil {
		return nil
	}
	s := NewService(m.cfg, m.keys)
	s.world = ctx.World
	s.SetRecorder(ctx.World.Recorder)
	ctx.World.SetService(ServiceID, s)
	if s.players > 1 {
		ctx.World.SetView(localplay.HandoffID, localplay.Session(s))
	}
	if s.lobby != nil {
		ctx.World.SetView(localplay.ServiceID, localplay.Session(s))
	}
	ctx.World.SetView(inputactions.ReaderID, inputactions.Reader(s))
	ctx.World.SetView(inputactions.BindingEditorID, inputactions.BindingEditor(s))
	return nil
}

func (m *Module) DetachWorld(ctx *module.AttachContext) {
	if !ctx.Play || ctx.World == nil {
		return
	}
	if s := Of(ctx.World); s != nil {
		s.Close()
	}
	ctx.World.RemoveService(ServiceID)
	ctx.World.RemoveService(localplay.HandoffID)
	ctx.World.RemoveService(localplay.ServiceID)
	ctx.World.RemoveService(inputactions.ReaderID)
	ctx.World.RemoveService(inputactions.BindingEditorID)
}

func Of(w *engine.World) *Service {
	if w == nil {
		return nil
	}
	s, _ := engine.ServiceOf[*Service](w, ServiceID)
	return s
}

type frameSystem struct{}

func (frameSystem) Run(ctx *engine.Context) {
	s := Of(ctx.World)
	if s == nil {
		return
	}
	ck := Clock{Dt: ctx.Unscaled, Next: ctx.Tick + 1, Barrier: ctx.Barrier}
	if t := ctx.Time; t != nil {
		r := t.Span(clock.Real)
		ck.Real, ck.Dt = r.Elapsed, r.Delta
		ck.Game = t.Span(clock.Game).Elapsed
		ck.Next = t.Tick() + 1
		ck.Barrier = t.Barrier()
	}
	router, _ := engine.ServiceOf[inputactions.Router](ctx.World, inputactions.RouterID)
	if router != nil {
		var surface inputactions.Surface
		if ctx.Engine != nil {
			m := ctx.Engine.Metrics()
			surface = inputactions.Surface{Width: m.PixelW, Height: m.PixelH, Density: m.Density(), LogicalW: m.LogicalW, LogicalH: m.LogicalH, SafeInsets: m.SafeInsets}
		}
		if runner := frame.Of(ctx); runner != nil {
			out := runner.Output()
			if !out.Target.IsZero() || ctx.Engine == nil {
				surface = inputactions.Surface{Width: out.W, Height: out.H, Density: out.Scale}
			}
		}
		surface.Seconds = float32(min(.1, max(0, ck.Dt)))
		router.BeginInput(surface)
	}
	s.menu, _ = engine.ServiceOf[inputactions.SystemMenu](ctx.World, inputactions.SystemMenuID)
	s.frameInput(ctx.Input(), ck, router)
	s.menu = nil
}

type tickSystem struct{}

func (tickSystem) Run(ctx *engine.Context) {
	if s := Of(ctx.World); s != nil {
		s.Tick()
		if ui, ok := engine.ServiceOf[inputactions.CommandReceiver](ctx.World, inputactions.RouterID); ok {
			if s.history != nil && !s.world.Replaying() {
				ui.FixedInput(s.history)
			} else {
				ui.FixedInput(s)
			}
		}
	}
}

type tickEndSystem struct{}

func (tickEndSystem) Run(ctx *engine.Context) {
	if s := Of(ctx.World); s != nil {
		s.EndTick()
	}
}
