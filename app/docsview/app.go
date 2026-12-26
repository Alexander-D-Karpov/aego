//go:build aego_editor

package docsview

import (
	"fmt"
	"time"

	"go.akarpov.ru/aego/app/assembly"
	playmods "go.akarpov.ru/aego/app/assembly/playground"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/contracts/debugdraw"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	edclip "go.akarpov.ru/aego/editor/core/clipboard"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/docsession"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/ext/inspect"
	"go.akarpov.ru/aego/editor/panels/gameview"
	"go.akarpov.ru/aego/editor/panels/inspector"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/audio"
	actions "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/particles"
	particlecontrols "go.akarpov.ru/aego/modules/particles/editor/controls"
	"go.akarpov.ru/aego/modules/physics"
	scriptsystems "go.akarpov.ru/aego/modules/scripting/systems"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render"
	renderhost "go.akarpov.ru/aego/render/host"
	"go.akarpov.ru/aego/render/icons"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/frame"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/draw"
	"go.akarpov.ru/aego/ui/theme"
	"go.akarpov.ru/aego/ui/widgets"
)

const (
	appID      = "aego-docs"
	maxSprites = 16384
	gameShare  = 0.6
	stackBelow = 640
	// inspectorMin keeps field names and values readable in narrow embeds.
	inspectorMin = 400
	maxLines     = 200
	defaultW     = 960
	defaultH     = 440
)

var coreBlocks = []string{"window", "defaults"}

type Options struct {
	Headless  bool
	FrameTime float64
	Width     int
	Height    int
}

type Line struct {
	Text    string `json:"text"`
	Error   bool   `json:"error"`
	Warning bool   `json:"warning,omitempty"`
}

type App struct {
	OnChange func(text string)
	opt      Options
	types    *scene.Types
	man      *module.Manifest
	e        *engine.Engine
	renderer *render.Renderer
	loader   *loader.Loader
	ui       *core.Context
	clip     *docsession.Clipboard
	session  *docsession.Session
	scripts  *scriptHost
	insp     *inspector.Panel
	game     *gameview.Panel
	list     *draw.List
	log      *log.Logger
	lines    []Line
	textOn   bool
	shown    *engine.World
	closed   bool
	events   eventJournal
	control  ControlState
	viewport Viewport

	barHeight, rowHeight float32
}

func trySection(id string) *aetext.Node {
	if id == audio.RoutingID {
		return audio.ExampleMixer()
	}
	return nil
}

func New(opt Options) (*App, error) {
	if opt.Width <= 0 || opt.Height <= 0 {
		opt.Width, opt.Height = defaultW, defaultH
	}
	a := &App{opt: opt, clip: &docsession.Clipboard{}}
	a.log = log.New(log.FuncSink(a.record))
	a.log.SetLevel(log.Info)
	var err error
	if a.types, err = assembly.NewTypes(); err != nil {
		return nil, err
	}
	reg := bind.New()
	if a.man, err = playmods.Catalog().Load(a.types, reg, assembly.Options{Seed: 1}); err != nil {
		return nil, err
	}
	sections, err := a.man.LoadSections(trySection, coreBlocks...)
	if err != nil {
		return nil, err
	}
	// Title mode keeps controls shared until a sample explicitly requests a lobby.
	if c, ok := module.SectionValue[actions.Config](sections, actions.ID); ok {
		c.Players, c.Lobby = 2, "title"
	}
	if err := a.types.Schema().Freeze(); err != nil {
		return nil, err
	}
	if err := scriptsystems.Freeze(reg, a.types.Schema()); err != nil {
		return nil, err
	}
	rmod := renderhost.New(render.Options{MaxSprites: maxSprites})
	b := engine.NewBuilder(engine.Config{
		Title:             "Aego",
		Width:             opt.Width,
		Height:            opt.Height,
		Headless:          opt.Headless,
		HeadlessFrameTime: opt.FrameTime,
		VSync:             platform.VSyncOn,
		AppID:             appID,
		Seed:              1,
		LoopScope:         engine.ScopeEditor,
	}).WithLogger(a.log).Use(rmod)
	if err := frame.Register(b.Registry()); err != nil {
		return nil, err
	}
	if ts, ok := module.SectionValue[base.Settings](sections, base.Section); ok {
		b.Configure(ts.Apply)
	}
	b.Use(a.man.Engine())
	if a.e, err = b.Build(); err != nil {
		return nil, err
	}
	a.renderer = rmod.Renderer()
	a.loader = loader.New(a.e.GPU(), a.renderer.Textures(), a.log)
	a.loader.SetMaterials(a.renderer.Materials())
	if err := a.loader.Mount(asset.NewIndex(), a.e.VFS()); err != nil {
		a.Close()
		return nil, err
	}
	a.e.SetService(loader.ServiceID, a.loader)
	playmods.UseMemorySaves(a.e)
	a.e.SetService(renderhost.ServiceID, a.renderer)
	profile, err := a.man.NewSettings()
	if err != nil {
		a.Close()
		return nil, err
	}
	if err := a.man.Init(&module.InitContext{Engine: a.e, Assets: a.loader, Log: a.log, Editor: true, Sections: sections, Settings: profile}); err != nil {
		a.Close()
		return nil, err
	}
	profile.Freeze()
	profile.Start()
	a.initUI()
	a.scripts = &scriptHost{onComponentCall: a.events.methodCalled, reg: reg, types: a.types, man: a.man, log: a.log}
	a.session = docsession.New(docsession.Options{
		Engine: a.e, Renderer: a.renderer, Loader: a.loader, Types: a.types, Sections: sections,
		Scripts:    a.scripts,
		UI:         a.ui,
		Clipboard:  a.clip,
		Log:        a.log,
		Bare:       true,
		AfterStart: a.watchSignals,
		BeforeStart: func() {
			a.events.clear()
			// The documentation runtime never mounts a player's on-disk profile.
			if profile.Dirty() {
				if err := profile.SwitchProfile(nil, "try", nil); err != nil {
					a.log.With(log.Engine).Warn(err.Error())
				}
			}
			// Each Try run owns its ephemeral saves. A worker from a previous run can finish without writing into the replacement scene's store.
			playmods.UseMemorySaves(a.e)
		},
		OnChange: func(t []byte) {
			if a.OnChange != nil {
				a.OnChange(string(t))
			}
		},
	})
	return a, a.initPanels()
}

// SetTheme switches the Try it view to the site's theme, "light" or "dark" (D345).
func (a *App) SetTheme(name string) {
	if a.ui == nil {
		return
	}
	if name == "light" {
		a.ui.Theme = theme.Light()
	} else {
		a.ui.Theme = theme.Editor()
	}
	a.barHeight, a.rowHeight = a.ui.Theme.BarHeight, a.ui.Theme.RowHeight
}

func (a *App) initUI() {
	r := a.renderer
	ui := core.New(r.UIFont())
	ui.Clipboard = a.clip
	if sh, err := draw.NewShapes(a.e.GPU(), r.Textures()); err == nil {
		ui.SetShapes(sh)
	}
	if set, err := text.LoadSet(a.e.VFS(), r.Textures(), "engine://fonts", "ui", []int{12, 14, 16, 20}, []int{1, 2}); err == nil {
		ui.SetFonts(set)
	}
	if set, err := text.LoadSet(a.e.VFS(), r.Textures(), "engine://fonts", "ui-mono", []int{12, 14, 16, 20}, []int{1, 2}); err == nil {
		ui.SetMonoFonts(set)
	}
	if set, err := icons.Load(a.e.VFS(), r.Textures(), "engine://icons"); err == nil {
		ui.Icons = set
	}
	a.ui = ui
	a.SetTheme("dark")
}

func (a *App) initPanels() error {
	ctx := a.session.Editor()
	reg := inspect.NewRegistry()
	if err := reg.Load(a.types.Schema()); err != nil {
		return err
	}
	reg.SetEditor(ctx)
	if td, ok := a.types.Schema().ByName(particles.NameSystem); ok {
		if err := reg.RegisterCustomID(td.ID, particlecontrols.NewInspector(td)); err != nil {
			return err
		}
	}
	ids := make([]string, len(a.man.Modules))
	for i, m := range a.man.Modules {
		ids[i] = m.ID
	}
	reg.SetModules(ids)
	a.insp = inspector.New(reg, inspector.Deps{
		PreparedAssets: a.loader,
		Docs:           a.session,
		Selection:      a.session,
		Commands:       ctx.Commands,
		Notices:        ctx,
		Nav:            ctx,
		Problems:       ctx,
		Sections:       ctx.Sections,
		Clip:           edclip.EnvOf(ctx),
		Assets:         docsession.Unavailable{},
		Scenes:         docsession.Unavailable{},
		Collapsed:      ctx.Collapsed,
		Schema:         a.types.Schema(),
	})
	e := a.e
	a.game = gameview.New(a.session.Controller(), &services.Viewport{
		UI:       a.ui,
		GPU:      e.GPU(),
		Renderer: a.renderer,
		Shapes:   ctx.Shapes,
		Overlay:  &ctx.Overlay,
		OnRender: ctx.OnRender,
		Bare:     a.session.Bare(),
		RenderWorld: func(w *engine.World) {
			e.RunPhase(w, engine.PhaseRenderPrepare, engine.ScopeEditor, 0, 0)
			e.RunPhase(w, engine.PhaseRender, engine.ScopeEditor, 0, 0)
		},
	})
	if w, ok := e.Window().(interface {
		FenceTextInputClicks(func(mathx.Vec2, bool) bool)
	}); ok {
		w.FenceTextInputClicks(a.fenceInspectorClick)
	}
	return nil
}

func (a *App) record(r log.Record) {
	if len(a.lines) >= maxLines {
		a.lines = append(a.lines[:0], a.lines[len(a.lines)-maxLines/2:]...)
	}
	a.lines = append(a.lines, Line{Text: r.Msg, Error: r.Level > log.Info, Warning: r.Level == log.Warn})
}

func (a *App) Session() *docsession.Session {
	return a.session
}

func (a *App) Run() error {
	return a.e.Run(a)
}

func (a *App) Step(n int) error {
	var deadline time.Time
	for i := 0; i < n; {
		if !a.e.Step(a) {
			return a.e.Err()
		}
		if !a.control.waiting {
			i++
			continue
		}
		if deadline.IsZero() {
			deadline = time.Now().Add(5 * time.Second)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("component Try stalled on a level preparation barrier with %d frames left", a.control.Remaining)
		}
	}
	return nil
}

func (a *App) Init(*engine.Engine) error {
	return nil
}

func (a *App) Event(ev platform.Event) {
	switch ev.Kind {
	case platform.EvTextEditing:
		a.ui.SetComposition(ev.Str, int(ev.EditStart))
	case platform.EvTextInput:
		a.ui.SetComposition("", 0)
	case platform.EvWindowFocusLost:
		a.game.Release()
	case platform.EvMouseDown:
		if ev.Mouse.Button == input.MouseLeft {
			a.captureGameOnPointerDown(ev.Mouse.Pos)
		}
	}
}

// Capture Game View clicks before the next tick to keep same-frame key taps while respecting active controls.
func (a *App) captureGameOnPointerDown(pos mathx.Vec2) {
	if a.ui == nil || a.session == nil || a.session.Controller().Captured() ||
		a.ui.Focus() != 0 || a.ui.Active() != 0 || a.ui.Captured() != 0 ||
		a.ui.ModalActive() || a.ui.AnyPopup() {
		return
	}
	m := a.e.Metrics()
	if a.viewport.CanvasWidth != m.LogicalW || a.viewport.CanvasHeight != m.LogicalH {
		return
	}
	barHeight := a.ui.Theme.BarHeight
	body := mathx.Rect{Y: barHeight, W: float32(m.LogicalW), H: max(0, float32(m.LogicalH)-barHeight)}
	game, _ := layout(body, 1)
	if game.W <= 0 || game.H <= 0 || a.viewport.X != game.X || a.viewport.Y != game.Y ||
		a.viewport.Width != game.W || a.viewport.Height != game.H || !game.Contains(pos) {
		return
	}
	a.session.Controller().SetCapture(true, mathx.Vec2{X: game.X, Y: game.Y}, mathx.Vec2{X: game.W, Y: game.H})
}

// Fence only clicks in the Inspector actually presented at the current size. Keyboard input after a game-view click must not be delayed by this path.
func (a *App) fenceInspectorClick(pos mathx.Vec2, release bool) bool {
	if a.ui == nil || a.session == nil || !a.session.State().Loaded || a.ui.ModalActive() || a.ui.AnyPopup() ||
		(!release && (a.ui.Active() != 0 || a.ui.Captured() != 0)) {
		return false
	}
	m := a.e.Metrics()
	if a.viewport.CanvasWidth != m.LogicalW || a.viewport.CanvasHeight != m.LogicalH {
		return false
	}
	barHeight := a.ui.Theme.BarHeight
	body := mathx.Rect{Y: barHeight, W: float32(m.LogicalW), H: max(0, float32(m.LogicalH)-barHeight)}
	game, inspector := layout(body, 1)
	return game.W > 0 && game.H > 0 && inspector.W > 0 && inspector.H > 0 &&
		a.viewport.X == game.X && a.viewport.Y == game.Y && a.viewport.Width == game.W && a.viewport.Height == game.H &&
		inspector.Contains(pos)
}

func (a *App) cancelTextInputFence() {
	if a.e == nil {
		return
	}
	if w, ok := a.e.Window().(interface{ CancelTextInputFence() }); ok {
		w.CancelTextInputFence()
	}
}

func (a *App) discardDocumentText() {
	if a.ui != nil {
		a.ui.DiscardTextEdit()
	}
	a.cancelTextInputFence()
}

func (a *App) FixedUpdate(float64) {}

func layout(body mathx.Rect, gap float32) (game, insp mathx.Rect) {
	if body.W < stackBelow {
		h := min(body.H*0.48, body.W*0.72)
		return mathx.Rect{X: body.X, Y: body.Y, W: body.W, H: h},
			mathx.Rect{X: body.X, Y: body.Y + h + gap, W: body.W, H: max(0, body.H-h-gap)}
	}
	w := min(body.W*gameShare, body.W-inspectorMin)
	return mathx.Rect{X: body.X, Y: body.Y, W: w, H: body.H},
		mathx.Rect{X: body.X + w + gap, Y: body.Y, W: max(0, body.W-w-gap), H: body.H}
}

func (a *App) panel(f *services.Frame, r mathx.Rect, drawFn func(*services.Frame, mathx.Rect)) {
	ui := a.ui
	ui.Region(r)
	ui.PushClip(r)
	drawFn(f, r)
	ui.PopClip()
	ui.PopCursor()
}

func (a *App) toolbar(r mathx.Rect) {
	ui := a.ui
	st := a.session.State()
	playIcon := "play.pause"
	label, tip := i18n.Tr("editor.docsview.pause", "Pause"), i18n.Tr("editor.docsview.pause_tip", "Pause the simulation")
	if !st.Running || st.Paused {
		playIcon = "play.start"
		label, tip = i18n.Tr("editor.docsview.play", "Play"), i18n.Tr("editor.docsview.play_tip", "Run the simulation")
	}
	tb := widgets.BeginToolbar(ui, r)
	button := func(id, icon string, enabled bool, label, tip string) bool {
		if r.W < stackBelow {
			return tb.Button(ui.ID(id), icon, tip, false, enabled)
		}
		clicked, _ := tb.TextButton(ui.ID(id), label, tip)
		return enabled && clicked
	}
	if button("play", playIcon, true, label, tip) {
		a.session.TogglePause()
	}
	if button("reset", "ui.reset", true, i18n.Tr("editor.docsview.reset", "Reset"), i18n.Tr("editor.docsview.reset_tip", "Load the original scene again")) {
		if err := a.session.Reset(); err != nil {
			a.session.Editor().Notify(context.LevelError, err.Error())
		} else {
			a.cancelControlAdvance()
			a.discardDocumentText()
		}
	}
	if button("undo", "nav.back", st.CanUndo, i18n.Tr("editor.docsview.undo", "Undo"), i18n.Tr("editor.docsview.undo_tip", "Undo the last change")) {
		a.session.Undo()
	}
	if button("redo", "nav.forward", st.CanRedo, i18n.Tr("editor.docsview.redo", "Redo"), i18n.Tr("editor.docsview.redo_tip", "Redo the change")) {
		a.session.Redo()
	}
	if button("restart", "wave.loop", true, i18n.Tr("editor.docsview.restart", "Restart"), i18n.Tr("editor.docsview.restart_tip", "Restart with the current settings")) {
		if err := a.session.Restart(); err != nil {
			a.session.Editor().Notify(context.LevelError, err.Error())
		} else {
			a.cancelControlAdvance()
			a.discardDocumentText()
		}
	}
	if st.Paused {
		if button("step", "play.step", true, i18n.Tr("editor.docsview.step", "Step"), i18n.Tr("editor.docsview.step_tip", "Advance one simulation tick")) {
			a.session.Controller().StepFixed()
		}
	}
}

// showPhysics draws collider and joint outlines in the game view, since docs scenes have no art for them.
func (a *App) showPhysics() {
	w := a.session.Controller().World()
	if w == nil || w == a.shown {
		return
	}
	if d, ok := engine.ServiceOf[debugdraw.Draw](w, debugdraw.ServiceID); ok {
		d.Hide(physics.ChannelShapes, false)
		d.Hide(physics.ChannelJoints, false)
		a.shown = w
	}
}

func (a *App) Update(float64) {
	e := a.e
	now := e.Platform().Now()
	a.watchSignals()
	a.tickSession(e.MainWorld().Time.UnclampedDelta())
	a.showPhysics()
	ui := a.ui
	ui.Time = now
	m := e.Metrics()
	size := mathx.Vec2{X: float32(m.LogicalW), Y: float32(m.LogicalH)}
	th := &ui.Theme
	th.BarHeight, th.RowHeight = a.barHeight, a.rowHeight
	if size.X < stackBelow {
		th.BarHeight = min(50, size.X/6+2)
		th.RowHeight = 36
	}
	ui.Begin(e.Input(), size, m.Density())
	ui.Rect(mathx.Rect{W: size.X, H: size.Y}, th.Background)
	ctx := a.session.Editor()
	frame := services.Frame{UI: ui, DnD: ctx.DnD, Now: now, Focused: true}
	bar := mathx.Rect{W: size.X, H: th.BarHeight}
	a.toolbar(bar)
	body := mathx.Rect{Y: bar.H, W: size.X, H: max(0, size.Y-bar.H)}
	gameR, inspR := layout(body, 1)
	a.viewport = Viewport{X: gameR.X, Y: gameR.Y, Width: gameR.W, Height: gameR.H, CanvasWidth: m.LogicalW, CanvasHeight: m.LogicalH}
	a.viewport.InspectorX, a.viewport.InspectorY = inspR.X, inspR.Y
	a.panel(&frame, gameR, a.game.Draw)
	a.panel(&frame, inspR, a.insp.Draw)
	ctx.DnD.Frame(ui)
	a.list = ui.End()
	a.applyPlatform()
}

func (a *App) applyPlatform() {
	w := a.e.Window()
	if ti, ok := w.(platform.TextInputer); ok {
		want, r, cur := a.ui.WantsTextInput()
		if want != a.textOn {
			if want {
				ti.StartTextInput()
			} else {
				ti.StopTextInput()
			}
			a.textOn = want
		}
		if want {
			ti.SetTextInputArea(r, cur)
		}
	}
	if c, ok := w.(platform.Cursorer); ok {
		c.SetCursor(platform.CursorShape(a.ui.CursorShape()))
	}
}

func (a *App) Render(float64) {
	a.session.Editor().RunRenderHooks()
	if a.list == nil || a.list.Empty() {
		return
	}
	m := a.e.Metrics()
	v := view.ScreenView(m.PixelW, m.PixelH, m.Density())
	v.Clear = a.ui.Theme.Background
	v.DoClear = true
	v.Label = "docs.ui"
	white := a.renderer.White()
	if f := a.ui.Font(); f != nil && !f.White.IsZero() {
		white = f.White
	}
	f := a.renderer.View(v)
	a.list.Flush(f, a.ui.Font(), white, 0)
	f.End()
}

func (a *App) Shutdown() {
	a.session.Close()
	a.game.Close()
}

func (a *App) Close() {
	if a.closed {
		return
	}
	a.closed = true
	a.events.clear()
	if a.session != nil {
		a.session.Close()
	}
	if a.game != nil {
		a.game.Close()
	}
	a.man.Shutdown()
	if a.e != nil {
		a.e.Close()
	}
	if a.loader != nil {
		a.loader.Close()
	}
}
