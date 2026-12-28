package settings

import (
	"go.akarpov.ru/aego/contracts/localization"
	"go.akarpov.ru/aego/platform"

	"go.akarpov.ru/aego/engine/schema"
	"slices"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/scene/frame"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/vm"
)

const (
	ID           = "settings"
	ScriptModule = "aego/settings"
	ServiceView  = ID + ".view"
	SystemTick   = ID + ".tick"
	SystemDraw   = ID + ".draw"
	ActionToggle = "ToggleSettings"
	ContextView  = "Settings"
	saveDelay    = 0.5
	EventChanged = "OnSettingChanged"
	KeyLanguage  = ID + ".language"
)

type Module struct {
	preferences   []string
	st            *es.Store
	draft         *es.Tx
	now           float64
	touched       float64
	unsub         func()
	offBackground func()
	ev            scriptevents.EventID
	worlds        []*engine.World
	arg           [1]vm.Value
}

func New() *Module {
	return &Module{}
}

func (*Module) Info() module.Info {
	return module.Info{ID: ID, Version: engine.Version, Requires: []string{"input"}, Builtin: true, DisplayName: "Settings", DocsOrder: 110, DocsIcon: "cat.settings"}
}

func (m *Module) Register(r *module.Registry) error {
	registerDocs(r)
	r.Provide(inputactions.Kind, inputactions.Set{
		Actions:  []inputactions.Action{{Name: ActionToggle, Type: "button", Bindings: []string{"Key.F10"}}},
		Contexts: []inputactions.Context{{Name: ContextView, Priority: 1000, Consume: true, Actions: []string{ActionToggle}, Default: true}},
	})
	r.Provide(localization.PreferenceKind, KeyLanguage)
	r.SettingsVersion(2, migrateLanguage)
	r.Setting(es.Desc{
		ID: KeyLanguage, Kind: schema.KindString, Default: schema.String("auto"), Title: "Language",
		Doc:      "Language of the settings and of the game's translated texts. Automatic follows the system.",
		Category: es.CategoryLanguage, Order: 10, Flags: es.User | es.Project, Suggestions: m.languageChoices, Validate: language,
	})
	m.ev = r.ScriptEvent(scriptevents.Event{
		Name:   EventChanged,
		Params: []abi.TypeRef{abi.T(abi.String)},
		Names:  []string{"id"},
		Doc:    "OnSettingChanged runs on every script with this method after a setting's effective value changed: Apply, Revert, an override or a confirmation timeout.",
	})
	r.System(engine.SystemDesc{ID: SystemTick, Phase: engine.PhaseFrameBegin, Scope: engine.ScopeFrame, System: tickSystem{m: m}})
	r.System(engine.SystemDesc{
		ID: SystemDraw, Phase: engine.PhaseRenderUI, Scope: engine.ScopePlay,
		After: []string{frame.SystemMenus}, Before: []string{frame.SystemOverlays}, System: drawSystem{},
	})
	if r.Bindings() != nil {
		installScript(r.ScriptModule(ScriptModule), m)
		r.Provide(es.ScriptKeysKind, es.ScriptKeys{Module: ScriptModule, Guide: ID, Accepts: acceptsSetting})
	}
	return nil
}

func (m *Module) Init(ctx *module.InitContext) error {
	m.st = ctx.Settings
	if ctx.Engine != nil {
		if l, ok := ctx.Engine.Window().(platform.Localer); ok {
			m.preferences = l.PreferredLocales()
		}
	}
	if m.st != nil {
		m.unsub = m.st.Subscribe(0, m.changed)
		if ctx.Engine != nil {
			m.offBackground = ctx.Engine.OnBackground(m.cancelTrial)
		}
	}
	return nil
}

func (m *Module) cancelTrial() {
	if m.st != nil {
		_ = m.st.RevertPending()
	}
}

func (m *Module) Shutdown() {
	if m.offBackground != nil {
		m.offBackground()
		m.offBackground = nil
	}
	m.cancelTrial()
	if m.st != nil && m.st.Dirty() {
		_ = m.st.Save()
	}
	if m.unsub != nil {
		m.unsub()
		m.unsub = nil
	}
}

func (m *Module) AttachWorld(ctx *module.AttachContext) error {
	if !ctx.Play || ctx.World == nil || m.st == nil {
		return nil
	}
	v := NewView(m.st, ctx.World)
	v.platformLanguages = m.preferences
	ctx.World.SetService(ServiceView, v)
	ctx.World.SetView(inputactions.SystemMenuID, inputactions.SystemMenu(v))
	m.worlds = append(m.worlds, ctx.World)
	return nil
}

func (m *Module) DetachWorld(ctx *module.AttachContext) {
	if !ctx.Play || ctx.World == nil {
		return
	}
	if v := Of(ctx.World); v != nil {
		v.Close()
	}
	ctx.World.RemoveService(inputactions.SystemMenuID)
	ctx.World.RemoveService(ServiceView)
	m.worlds = slices.DeleteFunc(m.worlds, func(w *engine.World) bool { return w == ctx.World })
}

func (m *Module) tx() *es.Tx {
	if m.draft == nil || m.draft.Done() {
		m.draft = m.st.Begin()
	}
	return m.draft
}

func Of(w *engine.World) *View {
	v, _ := engine.ServiceOf[*View](w, ServiceView)
	return v
}

type tickSystem struct {
	m *Module
}

func (t tickSystem) Run(ctx *engine.Context) {
	m := t.m
	if m.st == nil {
		return
	}
	m.now = ctx.Engine.Platform().Now()
	m.st.Tick(m.now)
	if _, waiting := m.st.Pending(); !waiting && m.st.Dirty() && m.now-m.touched >= saveDelay {
		_ = m.st.Save()
	}
}

type drawSystem struct{}

func (drawSystem) Run(ctx *engine.Context) {
	v := Of(ctx.World)
	if v == nil {
		return
	}
	if !v.open || v.InDocument() {
		return
	}
	if fr := frame.Of(ctx); fr != nil && fr.Renderer() != nil {
		v.draw(ctx, fr)
	}
}

func (m *Module) changed(k es.Key) {
	m.touched = m.now
	if m.ev == scriptevents.NoEvent || len(m.worlds) == 0 {
		return
	}
	d := m.st.Desc(k)
	if d == nil {
		return
	}
	for _, w := range m.worlds {
		sink, ok := engine.ServiceOf[scriptevents.Sink](w, scriptevents.ServiceID)
		if !ok {
			continue
		}
		b, ok1 := sink.(scriptevents.Broadcaster)
		in, ok2 := sink.(scriptevents.Strings)
		if !ok1 || !ok2 {
			continue
		}
		m.arg[0] = in.Intern(d.ID)
		b.Broadcast(m.ev, m.arg[:])
	}
}
