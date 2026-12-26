// Package gameui binds retained screens to the scene and the world's input and render phases.
package gameui

import (
	"fmt"
	"math"

	"go.akarpov.ru/aego/asset"
	access "go.akarpov.ru/aego/contracts/accessibility"
	"go.akarpov.ru/aego/contracts/dialogueui"
	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/contracts/localization"
	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/scene/frame"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/bind"
)

const (
	ID           = "gameui"
	NameRoot     = ID + ".UIRoot"
	ServiceID    = ID + ".host"
	SystemDraw   = ID + ".draw"
	CodeDocument = asset.CodeGameDocument
)

type UIRoot struct {
	Document asset.Ref[asset.UIDocument] `aego:"document,asset=uidoc"`
	Player   int32                       `aego:"player,min=-1,max=3"`
	Order    int32                       `aego:"order"`
	Visible  bool                        `aego:"visible"`
	Scale    float32                     `aego:"scale,min=0.25,max=4"`
}

func DefaultRoot() UIRoot { return UIRoot{Player: -1, Visible: true, Scale: 1} }

func (r *UIRoot) validate() error {
	if r.Player < -1 || r.Player > 3 {
		return fmt.Errorf("player must be -1 or a slot from 0 to 3")
	}
	if math.IsNaN(float64(r.Scale)) || r.Scale < 0.25 || r.Scale > 4 {
		return fmt.Errorf("screen scale must be between 0.25 and 4")
	}
	return nil
}

type Module struct {
	preferences                         access.Preferences
	scaleKey                            string
	action, commandEvent, languageEvent scriptevents.EventID
	languages                           []string
	languageKey                         string
	settings                            *settings.Store
}

func (m *Module) Init(ctx *module.InitContext) error {
	m.settings = ctx.Settings
	if v := ctx.Provided(access.ProfileKind); len(v) == 1 {
		m.preferences, _ = v[0].Value.(access.Preferences)
	}
	if v := ctx.Provided(access.ScaleKind); len(v) == 1 {
		m.scaleKey, _ = v[0].Value.(string)
	}
	if p := ctx.Provided(localization.PreferenceKind); len(p) == 1 {
		m.languageKey, _ = p[0].Value.(string)
	}
	if ctx.Engine != nil {
		if src, ok := ctx.Engine.Window().(platform.Localer); ok {
			m.languages = src.PreferredLocales()
		}
	}
	return nil
}
func (m *Module) Shutdown() { m.settings = nil }

func New() *Module { return &Module{action: scriptevents.NoEvent} }

func (*Module) IconDir() string { return "modules/gameui/res/icons/src" }

func (*Module) Info() module.Info {
	return module.Info{ID: ID, Version: engine.Version, Builtin: true, Requires: []string{"input", "script"}, DisplayName: "Game UI", DocsIcon: "cat.gameui", DocsOrder: 46, Codes: []string{CodeDocument}}
}

func (m *Module) Register(r *module.Registry) error {
	root := module.Component[UIRoot](r, schema.Name(NameRoot),
		schema.Doc("Displays a game screen and sends button actions to scripts on this node."),
		schema.FieldDoc("document", "The screen to display. Choose an imported .aeui document."),
		schema.FieldDoc("player", "Input owner. Use −1 for a shared screen or a slot from 0 to 3."),
		schema.FieldDoc("order", "Larger values draw in front and receive input first."),
		schema.FieldDoc("visible", "Open the screen while this node is enabled."),
		schema.FieldDoc("scale", "Multiplier on the fitted logical screen size."),
	).Category("Game UI").Display("UI Root").Default(DefaultRoot).Icon("gameui.root").NodeIcon(25).CheckEdit((*UIRoot).validate).Validate(validateRoot).Template("UI Root", nil)
	root.Proc0("Open", func(_ *bind.Ctx, c *UIRoot) { c.Visible = true }, bind.Doc("Open shows the document on the next UI update."))
	root.Proc0("Close", func(_ *bind.Ctx, c *UIRoot) { c.Visible = false }, bind.Doc("Close hides the screen and releases its focus."))
	if err := root.Err(); err != nil {
		return err
	}
	r.Validator(string(asset.ArtUIDocument), checkDocument)
	r.Validator(string(asset.ArtLocales), func(c *module.AssetCheck) []problems.Diagnostic {
		src, _ := c.Data.(fontSource)
		if err := checkProjectFonts(src); err != nil {
			return []problems.Diagnostic{{Code: CodeDocument, Severity: problems.Error, BlocksPlay: true, Subject: problems.Subject{Kind: problems.SubjectAsset, File: c.Path, Asset: c.ID}, Message: err.Error()}}
		}
		return nil
	})
	m.languageEvent = r.ScriptEvent(scriptevents.Event{Name: "OnLanguageChanged", Params: []abi.TypeRef{abi.T(abi.String)}, Names: []string{"language"}, Doc: "OnLanguageChanged receives the effective language once the world has adopted a new catalog selection."})
	m.action = r.ScriptEvent(scriptevents.Event{Name: "OnUIAction", Params: []abi.TypeRef{abi.T(abi.String), abi.T(abi.Int)}, Names: []string{"action", "player"}, Doc: "OnUIAction receives the button action and player on the screen owner at the next fixed tick."})
	m.commandEvent = r.ScriptEvent(scriptevents.Event{Name: "OnUICommand", Params: []abi.TypeRef{abi.T(abi.String), abi.T(abi.Int), abi.T(abi.String), abi.T(abi.String), abi.T(abi.Float), abi.T(abi.Bool), abi.T(abi.Int), abi.T(abi.Int)}, Names: []string{"sender", "player", "action", "key", "value", "checked", "sequence", "tick"}, Doc: "OnUICommand delivers the placement ID, player, action, selected key or text, numeric and toggle values, unique command number and fixed tick. Handle either OnUICommand or OnUIAction for a single game effect."})
	r.System(engine.SystemDesc{ID: ID + ".presentation", Phase: engine.PhaseAnimation, Scope: engine.ScopePlay, Pause: engine.PauseAlways, System: presentationSystem{}})
	r.System(engine.SystemDesc{ID: SystemDraw, Phase: engine.PhaseRenderUI, Scope: engine.ScopePlay, Pause: engine.PauseAlways, After: []string{frame.SystemPresent}, Before: []string{frame.SystemMenus}, System: drawSystem{}})
	registerDocs(r)
	if r.Bindings() != nil {
		installScript(r.ScriptModule(ScriptModule))
	}
	return nil
}

func validateRoot(c module.ValidateContext, root *UIRoot) []problems.Diagnostic {
	err := root.validate()
	if err == nil {
		if root.Document.IsZero() {
			err = fmt.Errorf("choose an imported .aeui document for UI Root")
		} else if resolver, ok := c.Scene.Resolver().(uidoc.Source); ok {
			if _, ok := resolver.UIDocument(root.Document.ID); !ok {
				err = fmt.Errorf("UI document %s is missing or has the wrong type", root.Document.ID)
			}
		}
	}
	if err == nil {
		return nil
	}
	return []problems.Diagnostic{{Code: CodeDocument, Severity: problems.Error, BlocksPlay: true, Message: err.Error()}}
}

func checkDocument(c *module.AssetCheck) []problems.Diagnostic {
	src, _ := c.Data.(uidoc.Source)
	tpl, err := uidoc.Expand(c.ID, src)
	if err == nil {
		var fonts fontStore
		source, _ := c.Data.(fontSource)
		err = fonts.check(source, tpl, 0, true)
	}
	if err != nil {
		return []problems.Diagnostic{{Code: CodeDocument, Severity: problems.Error, BlocksPlay: true, Subject: problems.Subject{Kind: problems.SubjectAsset, File: c.Path, Asset: c.ID}, Message: err.Error()}}
	}
	return nil
}

func (m *Module) AttachWorld(ctx *module.AttachContext) error {
	if !ctx.Play || ctx.Scene == nil || ctx.World == nil {
		return nil
	}
	h := &Host{settings: m.settings, scene: ctx.Scene, world: ctx.World, action: m.action, commandEvent: m.commandEvent}
	if ctx.Log != nil {
		h.log = ctx.Log.With(log.Engine)
	}
	if err := h.startTranslations(m); err != nil {
		h.close()
		return err
	}
	h.accessKeys, h.scaleKey = m.preferences, m.scaleKey
	h.setupAccess()
	ctx.World.SetService(ServiceID, h)
	ctx.World.SetView(dialogueui.ServiceID, dialogueui.View(h))
	ctx.World.SetView(inputactions.RouterID, inputactions.Router(h))
	ctx.World.SetView(access.LineService, access.LineReader(h))
	return nil
}

func (m *Module) DetachWorld(ctx *module.AttachContext) {
	if ctx.World == nil || !ctx.Play {
		return
	}
	if h := Of(ctx.World); h != nil {
		h.close()
	}
	ctx.World.RemoveService(dialogueui.ServiceID)
	ctx.World.RemoveService(inputactions.RouterID)
	ctx.World.RemoveService(access.LineService)
	ctx.World.RemoveService(localization.ServiceID)
	ctx.World.RemoveService(i18n.GameService)
	ctx.World.RemoveService(ServiceID)
}

func Of(w *engine.World) *Host {
	if w == nil {
		return nil
	}
	h, _ := engine.ServiceOf[*Host](w, ServiceID)
	return h
}
