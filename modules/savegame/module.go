package savegame

import (
	"strings"

	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/savegame/save"
)

const (
	ID             = "save"
	SystemStep     = ID + ".step"
	ScriptModule   = "aego/save"
	EventSave      = "OnSave"
	EventLoad      = "OnLoad"
	MarkerName     = "save.Persist"
	SlotCheckpoint = "checkpoint"
	SlotAutosave   = "autosave"
)

type Persist struct {
	NoTransform bool `aego:"noTransform"`
	NoEnabled   bool `aego:"noEnabled"`
}

type Events struct {
	Save scriptevents.EventID
	Load scriptevents.EventID
}

type Result struct {
	Slot string
	Load bool
	Err  error
}

type Module struct {
	ev           Events
	sections     []module.OwnedSection
	game         string
	eng          *engine.Engine
	log          *log.ChannelLogger
	global       aetext.Node
	factRevision uint64
	pending      *save.Doc
	seats        func(localplay.Session)
	unknown      []save.Section
	playtime     float64
	autosave     float64
	last         Result
	rev          uint64
	writeID      int64
}

func New() *Module {
	return &Module{ev: Events{Save: scriptevents.NoEvent, Load: scriptevents.NoEvent}}
}

func (*Module) Info() module.Info {
	return module.Info{ID: ID, Version: engine.Version, Requires: []string{"script", "spawn"}, Builtin: true, DisplayName: "Saving", DocsOrder: 80, DocsIcon: "comp.persist"}
}

func (m *Module) Register(r *module.Registry) error {
	registerDocs(r)
	if err := module.Component[Persist](r, schema.Name(MarkerName),
		schema.Doc("Saves the node's transform and enabled flag in save games."),
		schema.FieldDoc("noTransform", "Leaves the transform out of save games, for nodes whose position comes from elsewhere."),
		schema.FieldDoc("noEnabled", "Leaves the enabled flag out of save games.")).
		Category("Engine").Display("Persist").Icon("comp.persist").Err(); err != nil {
		return err
	}
	m.ev.Save = r.ScriptEvent(scriptevents.Event{Name: EventSave,
		Doc: "OnSave runs on every script that has it while a game is saved; write values with save.Put*."})
	m.ev.Load = r.ScriptEvent(scriptevents.Event{Name: EventLoad,
		Doc: "OnLoad runs after Ready on every script that has it when a saved game is loaded; read values with save.Get*."})
	r.System(engine.SystemDesc{ID: SystemStep, Phase: engine.PhaseAnimation, Scope: engine.ScopePlay, Pause: engine.PauseAlways, System: step{}})
	if r.Bindings() != nil {
		installScript(r.ScriptModule(ScriptModule), m)
	}
	r.Finalize(func(r *module.Registry) error {
		m.sections = r.SaveSections()
		var games []string
		for _, info := range r.GameModules() {
			games = append(games, info.ID+"@"+info.Version)
		}
		m.game = strings.Join(games, ",")
		return nil
	})
	return nil
}

func (m *Module) Init(ctx *module.InitContext) error {
	m.eng = ctx.Engine
	lg := ctx.Log
	if lg == nil {
		lg = log.Nop()
	}
	m.log = lg.With(log.Channel(ID))
	return nil
}

func (m *Module) logger() *log.ChannelLogger {
	if m.log == nil {
		m.log = log.Nop().With(log.Channel(ID))
	}
	return m.log
}

func (m *Module) AttachWorld(ctx *module.AttachContext) error {
	if !ctx.Play || ctx.World == nil || ctx.Scene == nil {
		return nil
	}
	s := NewService(m, ctx.World, ctx.Scene)
	ctx.World.SetService(persistence.ServiceID, s)
	s.pending, s.seats = m.pending, m.seats
	m.pending, m.seats = nil, nil
	return nil
}

func (m *Module) RestoreWorld(ctx *module.AttachContext) error {
	if !ctx.Play || ctx.World == nil || ctx.Scene == nil {
		return nil
	}
	s := Of(ctx.World)
	if s == nil || s.pending == nil {
		return nil
	}
	doc, seats := s.pending, s.seats
	s.pending, s.seats = nil, nil
	if seats != nil {
		if next, ok := engine.ServiceOf[localplay.Session](ctx.World, localplay.HandoffID); ok {
			seats(next)
		}
	}
	err := s.applyPrepared(doc)
	m.finish(Result{Slot: doc.Meta.Name, Load: true, Err: err})
	return err
}

func (*Module) DetachWorld(ctx *module.AttachContext) {
	if ctx.Play && ctx.World != nil {
		ctx.World.RemoveService(persistence.ServiceID)
	}
}

func (m *Module) finish(r Result) {
	m.last = r
	m.rev++
	action, what := "save", "saved"
	if r.Load {
		action, what = "load", "loaded"
	}
	if r.Err != nil {
		switch errs.CodeOf(r.Err) {
		case errs.AssetNotFound, errs.AssetNotMounted, errs.SceneIOVersion:
			if m.eng != nil {
				if host, ok := engine.Service[persistence.SaveRecovery](m.eng, persistence.HostID); ok {
					host.SaveUnavailable()
				}
			}
		}
		m.logger().Error("cannot "+action+" the game", log.F("slot", r.Slot), log.F("err", r.Err.Error()))
		return
	}
	m.logger().Info("game "+what, log.F("slot", r.Slot))
}

func (m *Module) Last() (Result, uint64) {
	return m.last, m.rev
}

func (m *Module) Playtime() float64 {
	return m.playtime
}

func (m *Module) Global(key string) (aetext.Value, bool) {
	return m.global.Field(key)
}

func (m *Module) SetGlobal(key string, v aetext.Value) {
	m.global.SetField(key, v)
	m.factRevision++
}

func (m *Module) store() *save.Store {
	if m.eng == nil {
		return nil
	}
	st, _ := engine.Service[*save.Store](m.eng, persistence.StoreID)
	return st
}

func (m *Module) encode(st *save.Store, slot string, doc *save.Doc, finish func(error)) {
	var check func(ids.AssetID) error
	if m.eng != nil && doc.Meta.Content.Valid() {
		if host, ok := engine.Service[persistence.SavePackages](m.eng, persistence.HostID); ok {
			check = host.CheckSaveScene
		}
	}
	run := func() {
		err := st.WriteChecked(slot, doc, check)
		done := func() { finish(err) }
		if m.eng != nil {
			m.eng.Jobs().OnMain(done)
			return
		}
		done()
	}
	if m.eng != nil {
		m.eng.Jobs().Submit(run)
		return
	}
	run()
}

func Of(w *engine.World) *Service {
	s, _ := engine.ServiceOf[*Service](w, persistence.ServiceID)
	return s
}

type step struct{}

func (step) Run(ctx *engine.Context) {
	if s := Of(ctx.World); s != nil {
		s.Step(ctx.Dt, ctx.Unscaled)
	}
}
