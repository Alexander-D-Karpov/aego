package shell

import (
	"os"
	"path"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/editor/core/agentui"
	"go.akarpov.ru/aego/editor/core/assetfiles"
	"go.akarpov.ru/aego/editor/core/assetops"
	edclip "go.akarpov.ru/aego/editor/core/clipboard"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/dataedit"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/favorites"
	"go.akarpov.ru/aego/editor/core/fieldgizmo"
	"go.akarpov.ru/aego/editor/core/follow"
	"go.akarpov.ru/aego/editor/core/gizmo"
	"go.akarpov.ru/aego/editor/core/play"
	pd "go.akarpov.ru/aego/editor/core/playdiff"
	"go.akarpov.ru/aego/editor/core/prefabs"
	"go.akarpov.ru/aego/editor/core/prefs"
	"go.akarpov.ru/aego/editor/core/presence"
	"go.akarpov.ru/aego/editor/core/presets"
	"go.akarpov.ru/aego/editor/core/preview"
	"go.akarpov.ru/aego/editor/core/refs"
	"go.akarpov.ru/aego/editor/core/sceneops"
	"go.akarpov.ru/aego/editor/core/selection"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/session"
	"go.akarpov.ru/aego/editor/core/shape"
	"go.akarpov.ru/aego/editor/core/tasks"
	"go.akarpov.ru/aego/editor/core/templates"
	"go.akarpov.ru/aego/editor/core/updateui"
	"go.akarpov.ru/aego/editor/core/vcs"
	"go.akarpov.ru/aego/editor/core/vectors"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/editor/ext/inspect"
	agentpanel "go.akarpov.ru/aego/editor/panels/agent"
	animpanel "go.akarpov.ru/aego/editor/panels/animation"
	"go.akarpov.ru/aego/editor/panels/animator"
	"go.akarpov.ru/aego/editor/panels/assets"
	"go.akarpov.ru/aego/editor/panels/batchrename"
	"go.akarpov.ru/aego/editor/panels/console"
	"go.akarpov.ru/aego/editor/panels/crashes"
	"go.akarpov.ru/aego/editor/panels/datatable"
	edocs "go.akarpov.ru/aego/editor/panels/docs"
	"go.akarpov.ru/aego/editor/panels/events"
	exportpanel "go.akarpov.ru/aego/editor/panels/export"
	"go.akarpov.ru/aego/editor/panels/gameview"
	"go.akarpov.ru/aego/editor/panels/health"
	"go.akarpov.ru/aego/editor/panels/help"
	"go.akarpov.ru/aego/editor/panels/hierarchy"
	"go.akarpov.ru/aego/editor/panels/inspector"
	playdiffpanel "go.akarpov.ru/aego/editor/panels/playdiff"
	eproblems "go.akarpov.ru/aego/editor/panels/problems"
	"go.akarpov.ru/aego/editor/panels/profiler"
	"go.akarpov.ru/aego/editor/panels/projectsettings"
	"go.akarpov.ru/aego/editor/panels/references"
	"go.akarpov.ru/aego/editor/panels/remoteart"
	"go.akarpov.ru/aego/editor/panels/saves"
	"go.akarpov.ru/aego/editor/panels/sceneview"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/editor/panels/search"
	"go.akarpov.ru/aego/editor/panels/taskcenter"
	"go.akarpov.ru/aego/editor/panels/vcsdiff"
	"go.akarpov.ru/aego/editor/panels/watch"
	"go.akarpov.ru/aego/editor/panels/welcome"
	"go.akarpov.ru/aego/editor/shell/addpalette"
	"go.akarpov.ru/aego/editor/shell/launcher"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/docs"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/scenario"
	"go.akarpov.ru/aego/render"
	"go.akarpov.ru/aego/render/icons"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/frame"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/dnd"
	"go.akarpov.ru/aego/ui/draw"
	"go.akarpov.ru/aego/ui/theme"
	"go.akarpov.ru/aego/ui/widgets"
)

const ChannelEditor log.Channel = "editor"

type Options struct {
	Diagnostics *stats.Diagnostics
	Project     *project.Project
	Pipeline    *pipeline.Pipeline
	Loader      *loader.Loader
	Types       *scene.Types
	Renderer    *render.Renderer
	Log         *log.Logger
	Panels      []workspace.Desc
	Modules     *module.Manifest
	Sections    *module.Sections
	Problems    *problems.Service
	Settings    *settings.Store
	Hooks       []module.Hook
	RenderStats func() render.Stats
	Supervised  bool
	Paced       bool
	Scripts     context.ScriptHost
	Code        *scripteditor.Host
	CreatedDirs []string
	DirsErr     error
	Help        *docs.Registry
	RunSnippet  func(code string) []string
	NewProject  func(dir, template string) (string, error)
	Crash       func(where string, rec any, stack []byte)
	Exporter    services.Exporter
	Relaunch    func(target, tab string) error
	// OpenExampleLink opens a separate confirmation launcher; it must not close or replace this project's open documents.
	OpenExampleLink func(raw string) error
	OpenPath        string
	NativeNote      string
	InspectScenario scenario.Inspect
	RunTests        func(context.TestRequest, func(context.TestRun))
	StopDebugTest   func()
	Recent          string
	LogsDir         string
	// PrefsDir holds prefs.aetext, the preferences shared by every project (D345).
	PrefsDir string
	// Agent runs the Agent panel; nil leaves the panel and its menu items out (D343).
	Agent agentui.Host
	// Updates is Aego's update service: the status bar offers a downloaded version, Help holds the choices (D362).
	Updates updateui.Host
	// Proxy starts the server the CLI and outside agents send commands to while the editor is open; its address goes in the editor lock.
	Proxy func() (url, token string, err error)
}

type App struct {
	remoteArt *remoteart.Panel
	// density overrides the window pixel density when above zero.
	density        float32
	prefs          *prefs.Prefs
	retheme        bool
	recent         []launcher.Entry
	recentNext     float64
	recentLoaded   bool
	recentLabels   []string
	recentScroll   float32
	testRun        context.TestRun
	testRevision   uint64
	testsCurrent   func() bool
	data           *dataedit.Service
	tablePanel     *datatable.Panel
	opt            Options
	eng            *engine.Engine
	ui             *core.Context
	ctx            *context.Editor
	ws             *workspace.Workspace
	list           *draw.List
	log            *log.ChannelLogger
	unlock         func()
	modals         []modal
	drops          []string
	dropPos        mathx.Vec2
	title          string
	textOn         bool
	captured       bool
	checkAt        float64
	recoverAt      float64
	recoveryAlert  bool
	discard        bool
	quitting       bool
	templates      *templates.Registry
	shapes         *shape.Registry
	inspectors     *inspect.Registry
	gizmos         *gizmo.Registry
	hierarchy      *hierarchy.Panel
	sceneView      *sceneview.Panel
	assetsPanel    *assets.Panel
	thumbs         *preview.Service
	presets        *presets.Service
	favs           *favorites.Store
	refs           *refs.Service
	refsPanel      *references.Panel
	missing        *references.Missing
	renameDlg      *batchrename.Dialog
	diffPanel      *vcsdiff.Panel
	healthP        *health.Panel
	exportP        *exportpanel.Panel
	native         *nativeMenu
	taskPanel      *taskcenter.Panel
	playDiff       *playdiffpanel.Dialog
	diffMode       pd.Mode
	diffAll        bool
	diffFull       pd.Result
	diffPending    bool
	diffDoc        document.ID
	diffRes        pd.Result
	tasks          *tasks.Queue
	files          *assetfiles.Files
	prefabs        *prefabs.Service
	gameView       *gameview.Panel
	recording      *gameRecording
	profiler       *profiler.Panel
	viewport       *services.Viewport
	settings       *projectsettings.Panel
	consoleSink    *console.Sink
	play           *play.Controller
	playReturn     document.ID
	ext            *ext.Registry
	restart        bool
	sessionAt      float64
	buildSeen      time.Time
	lastInput      float64
	lastFrame      time.Time
	buildState     widgets.DotState
	consolePanel   *console.Panel
	presence       *presence.Model
	agentSel       *selection.Service
	follow         *follow.Service
	inspectorPanel *inspector.Panel
	problemsPanel  *eproblems.Panel
	eventsPanel    *events.Panel
	watchPanel     *watch.Panel
	crashesPanel   *crashes.Panel
	savesPanel     *saves.Panel
	search         *search.Overlay
	addPal         *addpalette.Service
	animPanel      *animpanel.Panel
	animatorP      *animator.Panel
	agentP         *agentpanel.Panel
	agentPrefs     agentPreferences
	slicer         *sliceState
	folderWS       string
	folders        map[string]string
	shiftAt        float64
	shiftArmed     bool
	welcome        *welcome.Panel
	docs           *edocs.Panel
	keymap         *help.Keymap
	welcomeAt      float64
	genAtPlay      uint64
	wasPlaying     bool
	pulse          pulse
	playRect       mathx.Rect
	full           bool
	scriptLog      *log.ChannelLogger
	problemRev     uint64
	clip           *clipboard
	picker         scenePicker
	captures       []sceneCapture
	// updateTask shows a running download in the Task Center; rollbackSaid keeps the rollback notice to one.
	updateTask   *tasks.Task
	rollbackSaid bool
}

func New(opt Options) *App {
	return &App{opt: opt}
}

func (a *App) Context() *context.Editor {
	return a.ctx
}

func (a *App) Workspace() *workspace.Workspace {
	return a.ws
}

func (a *App) Data() *dataedit.Service {
	return a.data
}

func (a *App) Play() *play.Controller {
	return a.play
}

func (a *App) Extensions() *ext.Registry {
	return a.ext
}

func (a *App) Templates() *templates.Registry {
	return a.templates
}

func (a *App) Profiler() *profiler.Panel {
	return a.profiler
}

func (a *App) Inspector() *inspector.Panel {
	return a.inspectorPanel
}

func (a *App) Prefabs() *prefabs.Service {
	return a.prefabs
}

func (a *App) Viewport() *services.Viewport {
	return a.viewport
}

// UIList is for golden tests only; it returns the last built UI frame.
func (a *App) UIList() *draw.List {
	return a.list
}

func (a *App) Init(e *engine.Engine) error {
	a.eng = e
	lg := a.opt.Log
	if lg == nil {
		lg = e.Log()
	}
	a.log = lg.With(ChannelEditor)
	a.consoleSink = console.NewSink(4000)
	lg.AddSink(a.consoleSink)
	a.reportDirs()
	r := a.opt.Renderer
	ui := core.New(r.UIFont())
	a.prefs, _ = prefs.Load(a.opt.PrefsDir)
	a.setupFollow()
	if m := os.Getenv("AEGO_EDITOR_THEME"); m != "" {
		a.prefs.Theme = theme.ParseMode(m)
	}
	a.applyLanguage()
	ui.Theme = theme.For(a.prefs.Theme, a.systemDark())
	if sh, err := draw.NewShapes(e.GPU(), r.Textures()); err == nil {
		ui.SetShapes(sh)
	} else {
		a.log.Warn("ui shapes are unavailable, corners stay square", log.F("err", err.Error()))
	}
	if set, err := text.LoadSet(e.VFS(), r.Textures(), "engine://fonts", "ui", []int{12, 14, 16, 20}, []int{1, 2}); err == nil {
		ui.SetFonts(set)
	} else {
		a.log.Warn("ui fonts are missing, using the debug font", log.F("err", err.Error()))
	}
	if set, err := text.LoadSet(e.VFS(), r.Textures(), "engine://fonts", "ui-mono", []int{12, 14, 16, 20}, []int{1, 2}); err == nil {
		ui.SetMonoFonts(set)
	} else {
		a.log.Warn("code fonts are missing, the script editor uses the ui font", log.F("err", err.Error()))
	}
	a.clip = &clipboard{win: e.Window(), now: e.Platform().Now}
	ui.Clipboard = a.clip
	a.ui = ui
	if set, err := icons.Load(e.VFS(), r.Textures(), "engine://icons"); err == nil {
		set.OnMissing = func(id string) {
			a.log.Warn("icon is missing from the atlas", log.F("id", id))
		}
		ui.Icons = set
	} else {
		a.log.Warn("icon atlas is missing, run make genicons", log.F("err", err.Error()))
	}

	var res asset.Resolver
	if a.opt.Loader != nil {
		res = a.opt.Loader
	}
	p := a.opt.Project
	a.shapes = shape.NewRegistry()
	var sourceWrite func(func() error) error
	if a.opt.Pipeline != nil {
		sourceWrite = a.opt.Pipeline.GuardSourceWrite
	}
	a.ctx = &context.Editor{
		Engine:   e,
		Renderer: r,
		Project:  p,
		Pipeline: a.opt.Pipeline,
		Loader:   a.opt.Loader,
		Types:    a.opt.Types,
		SettingTypes: func(visit func(string, schema.Kind)) {
			if s := a.opt.Settings; s != nil {
				s.Each(func(_ settings.Key, d *settings.Desc) { visit(d.ID, d.Kind) })
			}
		},
		Docs:        document.NewManager(document.Options{Root: p.Root, Types: a.opt.Types, Resolver: res, Log: lg, OnChange: module.RunChanged, SourceWrite: sourceWrite, SaveMetadata: a.saveMetadata}),
		Selection:   selection.New(),
		Commands:    command.New(),
		UI:          ui,
		DnD:         &dnd.State{},
		Clipboard:   a.clip,
		Log:         a.log,
		Settings:    context.DefaultSettings(),
		RenderStats: a.opt.RenderStats,
		Scripts:     a.opt.Scripts,
		Collapsed:   map[string]bool{},
		Shapes:      a.shapes,
		Sections:    a.opt.Sections,
	}
	if a.opt.Agent != nil {
		a.agentP = agentpanel.New(agentpanel.Deps{Device: e.GPU(), Host: a.opt.Agent, Docs: a.ctx, Notices: a.ctx, Assets: a.assetPaths, Root: p.Root, Show: func() { a.ws.Show(agentpanel.ID) }, Highlight: edocs.Highlight, Open: a.openAgentLink,
			Follow: a.follow, Seconds: e.Platform().Now, FollowChanged: a.followChanged, Selection: a.ctx, BudgetsChanged: a.budgetsChanged})
		a.opt.Agent.SetBudgets(a.prefs.AgentBudgets)
	}
	a.ctx.Problems = a.opt.Problems
	if a.ctx.Problems == nil {
		a.ctx.Problems = problems.New()
	}
	a.ctx.Problems.Add(a.ctx.SceneChecks())
	if a.opt.RunTests != nil {
		a.ctx.Problems.Add(a.testChecks())
	}
	if a.ctx.Pipeline != nil {
		a.ctx.Problems.Add(a.ctx.ImportChecks())
	}
	a.ctx.Commands.OnError = func(id string, err error) {
		a.ctx.Notify(context.LevelError, err.Error())
	}
	a.ctx.DnD.Trace = func(event string, p dnd.Payload) {
		a.log.Debug("dnd "+event, log.F("kind", p.Kind), log.F("label", p.Label))
	}

	a.templates = templates.New()
	if a.opt.Modules != nil {
		if err := a.templates.Load(a.opt.Modules.Templates); err != nil {
			a.ctx.Notify(context.LevelError, err.Error())
		}
	}
	a.inspectors = inspect.NewRegistry()
	if err := a.inspectors.Load(a.opt.Types.Schema()); err != nil {
		a.ctx.Notify(context.LevelError, err.Error())
	}
	a.inspectors.SetEditor(a.ctx)
	if a.opt.Modules != nil {
		ids := make([]string, len(a.opt.Modules.Modules))
		for i, m := range a.opt.Modules.Modules {
			ids[i] = m.ID
		}
		a.inspectors.SetModules(ids)
	}
	a.gizmos = gizmo.NewRegistry()
	if err := fieldgizmo.Register(a.ctx, a.gizmos); err != nil {
		return err
	}
	a.play = play.New(a.ctx)
	a.play.SetBeforeStop(a.beforeStop)
	a.wireAnim()
	a.ctx.Play = a.play
	a.play.Subscribe(func(st play.State) {
		if st == play.Stopped {
			for _, d := range a.ctx.Docs.Docs() {
				a.ctx.PruneSelectionOf(d.ID)
			}
			a.afterPlay()
			if a.data != nil {
				a.data.PlayStopped()
			}
		}
	})
	if a.opt.Modules != nil {
		for _, m := range a.opt.Modules.Modules {
			if m.NonDeterministic != "" {
				a.play.SetBlocked(i18n.Tr("editor.shell.rewind_is_off_module_id", "Rewind is off: module {id} {nondeterministic}", i18n.Str("id", m.ID), i18n.Str("nondeterministic", m.NonDeterministic)))
				break
			}
		}
	}
	a.files = assetfiles.New(a.ctx)
	a.ctx.CreateAsset = a.files.CreateFile
	a.ctx.AssetTransaction = a.files.Transaction
	a.ctx.CreateAssetSources = a.files.CreateSources
	a.prefabs = prefabs.New(a.ctx)
	a.ctx.BeforeSwap = a.prefabs.External
	a.data = dataedit.New(a.ctx)
	inspectAsset := func(id ids.AssetID, reveal bool) {
		if !id.IsZero() {
			// Selection and double-click share one model; selecting never changes the active document presentation or writes metadata.
			_, _ = a.ctx.DocumentForAsset(id)
		}
		a.data.Inspect(id)
		if !id.IsZero() && reveal {
			a.ws.Show(workspace.Inspector)
		}
	}
	a.ctx.InspectAsset = func(id ids.AssetID) { inspectAsset(id, true) }
	a.data.OnLive = func() { a.play.Invalidate("a data asset was tuned during Play") }
	a.ctx.Selection.Subscribe(a.data.Clear)
	a.tablePanel = datatable.New(datatable.Deps{Data: a.data, Notices: a.ctx})
	a.templates.SetPrefabs(a.prefabs)
	a.tasks = tasks.New(tasks.Deps{
		Submit: func(fn func()) { e.Jobs().Submit(fn) },
		OnMain: func(fn func()) { e.Jobs().OnMain(fn) },
		Budget: 4 * time.Millisecond,
	})
	a.thumbs = preview.New(preview.Deps{
		Problems:   a.ctx.Problems,
		Docs:       a.ctx.Docs,
		Engine:     e,
		Pipeline:   a.opt.Pipeline,
		Renderer:   r,
		GPU:        e.GPU(),
		Types:      a.opt.Types,
		Resolver:   res,
		Shapes:     a.shapes,
		Tasks:      a.tasks,
		CacheRoot:  p.CacheDir(),
		Background: ui.Theme.SceneBg,
		Cover:      func() ids.AssetID { return a.opt.Project.MainScene },
		Reference: func() mathx.Vec2 {
			w := a.opt.Project.Window
			return mathx.Vec2{X: float32(w.Width), Y: float32(w.Height)}
		},
	})
	a.ctx.Thumbs = a.thumbs
	sops := sceneops.New(a.ctx, a.files.History())
	a.wirePalette(sops)
	a.refs = refs.New(a.ctx)
	a.refs.Prefabs = a.prefabs
	if a.opt.Code != nil {
		a.refs.Scripts = a.opt.Code
	}
	a.refs.Files = a.files.History()
	rd := references.Deps{
		BuildInfo: a.buildInfo, ShowExportAsset: a.showExportAsset,
		Refs: a.refs, Pipeline: a.opt.Pipeline, Docs: a.ctx, Selection: a.ctx, Nav: a.ctx, Notices: a.ctx, Tasks: a.tasks,
		Delete:        a.assetsPanel.ConfirmDelete,
		Show:          func(id ids.AssetID) { a.showReferences(id, nil) },
		ShowHierarchy: func() { a.ws.Show(workspace.Hierarchy) },
	}
	a.refsPanel = references.New(rd)
	a.ctx.FindAssetUses = func(id ids.AssetID) { a.showReferences(id, nil) }
	a.missing = references.NewMissing(rd)
	a.renameDlg = batchrename.New(batchrename.Deps{
		Pipeline: a.opt.Pipeline,
		Docs:     a.ctx,
		Exists:   func(rel string) bool { return assetops.Exists(a.ctx, rel) },
		Move:     a.moveAssets,
		Notices:  a.ctx,
	})
	prov, _ := vcs.Detect(p.Root)
	a.diffPanel = vcsdiff.New(vcsdiff.Deps{VCS: prov, Pipeline: a.opt.Pipeline, Docs: a.ctx, Selection: a.ctx, Notices: a.ctx, Tasks: a.tasks,
		ShowHierarchy: func() { a.ws.Show(workspace.Hierarchy) }})
	a.healthP = health.New(a.healthDeps())
	if err := a.initExport(); err != nil {
		return err
	}
	a.taskPanel = taskcenter.New(a.tasks)
	var compare func(string)
	if prov != nil {
		compare = a.compare
	}
	a.favs = favorites.Load(p.Root)
	if err := a.favs.Err(); err != nil {
		a.log.Warn("favorites are unreadable", log.F("err", err.Error()))
	}
	a.assetsPanel = assets.New(assets.Deps{
		Favorites:      a.favs,
		Refs:           a.refs,
		ShowReferences: a.showReferences,
		BatchRename:    a.batchRenameAssets,
		Compare:        compare,
		CreateActions:  func() []context.CreateAction { return a.ctx.CreateActions },
		ImportFile:     a.importAssetFile,
		EditSourceArt: func(id ids.AssetID) error {
			if a.ctx.EditSourceArt != nil {
				return a.ctx.EditSourceArt(id)
			}
			return nil
		},
		CanEditSourceArt: func(id ids.AssetID) bool {
			return a.ctx.CanEditSourceArt != nil && a.ctx.CanEditSourceArt(id)
		},
		Schema: a.opt.Types.Schema(),
		Inspect: func(id ids.AssetID) {
			// Updating the inspected model is harmless, but activating an Inspector tab in the same group would hide Assets between the two clicks.
			inspectAsset(id, assetClickMayRevealInspector(a.ws))
		},
		Viewable:  a.viewable,
		OpenTable: a.openTable,
		DataType:  a.data.TypeOf,
		Files:     a.files,
		Pipeline:  a.opt.Pipeline,
		Thumbs:    a.thumbs,
		Docs:      a.ctx,
		Selection: a.ctx,
		Scenes:    sops,
		Commands:  a.ctx.Commands,
		Notices:   a.ctx,
		Nav:       a.ctx,
		Project:   p,
		Prefabs:   a.prefabs,
	})
	a.assetsPanel.Instantiate = a.instantiatePrefab
	a.ctx.AssetFolder = func() string {
		dir := a.assetsPanel.Folder()
		for _, root := range []string{"assets", "scenes", "scripts", "prefabs"} {
			if dir == root || assetops.Under(dir, root) {
				return dir
			}
		}
		return "assets"
	}
	a.hierarchy = hierarchy.New(hierarchy.Deps{
		Templates: a.templates,
		Docs:      a.ctx,
		Selection: a.ctx,
		Commands:  a.ctx.Commands,
		Scenes:    sops,
		Notices:   a.ctx,
		Tools:     &a.ctx.Settings,
		Prefabs:   a.prefabs,
		Ask:       a.askHook(),
		Presence:  a.presence,
		AgentSel:  a.agentSel,
	})
	a.viewport = &services.Viewport{
		UI:       ui,
		GPU:      e.GPU(),
		Renderer: r,
		Shapes:   a.shapes,
		Overlay:  &a.ctx.Overlay,
		OnRender: a.ctx.OnRender,
		EffectPreview: func() (ids.NodeID, string) {
			if a.ctx.EffectPreview != nil {
				return a.ctx.EffectPreview()
			}
			return ids.NodeID{}, ""
		},
		CameraPreview: func() *scene.Scene {
			if view := a.ctx.SequencePreview; view != nil {
				if timeline := view(); timeline != nil {
					return timeline
				}
			}
			if a.ctx.CameraPreview != nil {
				return a.ctx.CameraPreview()
			}
			return nil
		},
		RenderWorld: func(w *engine.World) {
			e.RunPhase(w, engine.PhaseRenderPrepare, engine.ScopeEditor, 0, 0)
			e.RunPhase(w, engine.PhaseRender, engine.ScopeEditor, 0, 0)
		},
	}
	a.sceneView = sceneview.New(a.gizmos, sceneview.Deps{
		Preview: func(r *frame.Runner) {
			for _, draw := range a.ctx.ScenePreviews {
				draw(r)
			}
		},
		Dragging:  a.animDragging,
		Capture:   a.captureTexture,
		Viewport:  a.viewport,
		Resolver:  res,
		Docs:      a.ctx,
		Selection: a.ctx,
		Tools:     &a.ctx.Settings,
		Commands:  a.ctx.Commands,
		Notices:   a.ctx,
		Scenes:    sops,
		Files:     a.files,
		Pipeline:  a.opt.Pipeline,
		Project:   p,
		Templates: a.templates,
		Presence:  a.presence,
		AgentSel:  a.agentSel,
	})
	a.ctx.SceneLighting = a.sceneView
	a.ctx.NewScene = a.createScene
	a.ctx.NewPrefab = a.createPrefab
	a.gameView = gameview.New(a.play, a.viewport)
	a.setupRecording()
	a.ctx.GamePostOutput = a.gameView.PostOutput
	a.profiler = profiler.New(profiler.Deps{
		SourceMatches: a.sourceMatches,
		Scripts:       a.ctx.Scripts,
		Tracer:        e.Trace(),
		Root:          p.Root,
		Notices:       a.ctx,
		Nav:           a.ctx,
		PhaseAllocs:   e.PhaseAllocs,
		SetProbe:      e.SetPhaseAllocs,
		Sections:      func() []context.ProfilerSection { return a.ctx.Profiler },
		Throttled:     func() bool { return a.opt.Paced && a.idle() },
	})

	a.ws = workspace.New(p.Root, a.log)
	a.ws.Notices, a.ws.Tracer = a.ctx, e.Trace()
	a.consolePanel = console.New(a.consoleSink)
	if a.agentP != nil {
		a.consolePanel.Ask = func(snapshot string) {
			if draft := a.agentP.Input(); draft != "" {
				snapshot = draft + "\n\n" + snapshot
			}
			a.agentP.Ask(snapshot)
		}
	}
	a.problemsPanel = eproblems.New(a.ctx, a.ctx)
	a.problemsPanel.FindAssetUses = a.ctx.FindAssetUses
	a.problemsPanel.Ask = a.askHook()
	a.problemsPanel.Scene = func(path string) *scene.Scene {
		if d := a.ctx.Docs.Find(path); d != nil {
			return d.Scene()
		}
		return nil
	}
	playWorld := func() *engine.World { return a.play.World() }
	a.eventsPanel = events.New(events.Deps{World: playWorld, Selection: a.ctx, Notices: a.ctx, Root: p.Root})
	a.watchPanel = watch.New(watch.Deps{
		World: playWorld, Scripts: func() context.ScriptHost { return a.ctx.Scripts },
		Viewport: a.viewport, FrameLink: a.opt.Code.WatchLink,
	})
	a.crashesPanel = crashes.New(p.Root, a.ctx)
	a.crashesPanel.SourceMatches = a.sourceMatches
	a.crashesPanel.Tapes = a.play
	a.crashesPanel.Notices = a.ctx
	a.crashesPanel.Metrics = a.opt.Diagnostics
	a.savesPanel = saves.New(saves.Deps{
		Store: func() *save.Store {
			st, _ := engine.Service[*save.Store](e, persistence.StoreID)
			return st
		},
		Service: func() persistence.Service {
			w := a.play.World()
			if w == nil {
				return nil
			}
			s, _ := engine.ServiceOf[persistence.Service](w, persistence.ServiceID)
			return s
		},
		Label: func(id ids.AssetID) string {
			if a.opt.Pipeline != nil {
				if rel, ok := a.opt.Pipeline.PathOf(id); ok {
					return rel
				}
			}
			return id.Short()
		},
		Notices: a.ctx,
	})
	a.ctx.Crash = a.opt.Crash
	a.ws.OnCrash = func(id string, rec any, stack []byte) {
		if a.ctx.Crash != nil {
			a.ctx.Crash("panel "+id, rec, stack)
		}
	}
	a.ctx.ShowEvents = func(frame uint64) {
		a.ws.Show(events.ID)
		a.eventsPanel.Focus(frame)
	}
	a.play.SetBreak(func() (string, bool) {
		if why, ok := a.eventsPanel.Check(); ok {
			return why, true
		}
		return a.watchPanel.Check()
	})
	a.presets = presets.New(a.ctx)
	a.inspectorPanel = inspector.New(a.inspectors, inspector.Deps{
		FindAssetUses: a.ctx.FindAssetUses,
		Presets:       a.presets,
		Data:          a.data,
		Schema:        a.opt.Types.Schema(),
		Docs:          a.ctx,
		Selection:     a.ctx,
		Commands:      a.ctx.Commands,
		Notices:       a.ctx,
		Nav:           a.ctx,
		Problems:      a.ctx,
		Sections:      a.opt.Sections,
		Pipeline:      a.opt.Pipeline,
		Thumbs:        a.thumbs,
		AssetView:     a.assetView,
		Audition:      a.audition,
		Driven:        a.animDriven,
		AddComponent:  a.openAdd,
		Play:          a.play,
		Code:          func() context.ScriptNav { return a.ctx.Code },
		Clip:          edclip.EnvOf(a.ctx),
		Assets:        sops,
		Scenes:        sops,
		Collapsed:     a.ctx.Collapsed,
		Watch: func(expr string) {
			a.watchPanel.Add(expr)
			a.ws.Show(watch.ID)
		},
		Prefabs:       a.prefabs,
		Presence:      a.presence,
		AgentSel:      a.agentSel,
		Defer:         a.follow.Defer,
		StopFollowing: func() { a.follow.UserActive(e.Platform().Now()) },
	})
	a.docs = edocs.New(a.opt.Help, a.ctx, a.ctx)
	a.docs.Run = a.opt.RunSnippet
	a.ctx.ShowDocs = func(ref, query string) {
		a.ws.Show(edocs.ID)
		a.docs.Show(ref, query)
	}
	a.keymap = help.NewKeymap(a.ctx.Commands)
	var review func([]byte, []byte)
	if a.opt.Code != nil {
		review = a.opt.Code.ReviewSettings
	}
	a.settings = projectsettings.New(projectsettings.Deps{
		Manifest:    a.opt.Modules,
		ShowTool:    a.ws.Show,
		Tools:       a.ws.SettingsTools,
		Compare:     review,
		Project:     p,
		Sections:    a.opt.Sections,
		Settings:    a.opt.Settings,
		OnApply:     a.appliedSettings,
		Reconfigure: a.ReconfigureSettings,
		Pages:       func() []context.SettingsPage { return a.ctx.Pages },
		Pipeline:    a.opt.Pipeline,
		Notices:     a.ctx,
	})
	a.welcome = welcome.New(p.Root, a.welcomeChecks())
	a.welcome.Heading, _ = a.helpEntry("welcome")
	_, a.welcome.Outro = a.helpEntry("welcome/done")
	a.welcome.Reference = func() { a.ctx.ShowDocs(edocs.Language, "") }
	if a.opt.NewProject != nil {
		a.welcome.NewProject = a.askNewProject
		if a.opt.Relaunch != nil {
			a.welcome.NewProject = func() { a.switchTo("", tabNew) }
		}
		a.welcome.Empty = a.emptyProject
	}
	if err := a.registerPanels(); err != nil {
		return err
	}
	a.scriptLog = lg.With(log.Channel("script"))
	a.ctx.ShowProblems = func(filter string) {
		a.ui.SetFocus(0)
		a.ws.Focus(workspace.Problems)
		a.problemsPanel.Focus(filter)
	}
	a.ctx.RevealPath = func(rel string) {
		a.ws.Show(workspace.Assets)
		a.assetsPanel.Reveal(rel)
	}
	a.search = search.New(search.Deps{
		Tests:     a.testFiles,
		Guides:    a.docs.Guides,
		Thumbs:    a.thumbs,
		Favorites: a.favs,
		Pipeline:  a.opt.Pipeline,
		Symbols: func() []context.SearchItem {
			if a.ctx.Code == nil {
				return nil
			}
			return a.ctx.Code.Symbols()
		},
		Docs:      a.ctx,
		Selection: a.ctx,
		Commands:  a.ctx.Commands,
		Notices:   a.ctx,
		Nav:       a.ctx,
		Settings:  a.settingItems,
	})
	a.search.ShowHierarchy = func() { a.ws.Show(workspace.Hierarchy) }
	a.attachCode()
	if err := a.registerCommands(); err != nil {
		return err
	}
	if err := a.registerMeta(); err != nil {
		return err
	}
	if err := a.registerTime(); err != nil {
		return err
	}
	if err := a.registerPalette(); err != nil {
		return err
	}
	if err := a.registerAnimCommands(); err != nil {
		return err
	}
	if err := a.registerSearch(); err != nil {
		return err
	}
	if err := a.registerHelp(); err != nil {
		return err
	}
	if err := a.registerProject(); err != nil {
		return err
	}
	if err := a.registerWorkspaces(); err != nil {
		return err
	}
	if err := a.registerEditExtras(); err != nil {
		return err
	}
	if err := a.registerCapture(); err != nil {
		return err
	}
	if err := a.registerReferences(); err != nil {
		return err
	}
	if err := a.registerAssetTools(); err != nil {
		return err
	}
	a.playDiff = playdiffpanel.New(playdiffpanel.Deps{Docs: a.ctx, Notices: a.ctx,
		ShowAll: func() bool { return a.diffAll }, SetShowAll: func(on bool) { a.diffAll = on }})
	if err := a.registerPlayDiff(); err != nil {
		return err
	}
	a.ext = ext.New(ext.Deps{
		Editor:     a.ctx,
		Workspace:  a.ws,
		Inspectors: a.inspectors,
		Gizmos:     a.gizmos,
		Templates:  a.templates,
		Shapes:     a.shapes,
		Commands:   a.ctx.Commands,
		Schema:     a.opt.Types.Schema(),
	})
	if err := a.registerDocumentHandlers(); err != nil {
		return err
	}
	for _, h := range a.opt.Hooks {
		if err := a.ext.Run(h.Owner, h.Fn); err != nil {
			a.ctx.Notify(context.LevelError, i18n.Note("editor.shell.extension_owner_failed_to_register", "extension {owner} failed to register: {error}", i18n.Str("owner", h.Owner), i18n.Str("error", err.Error())))
		}
	}
	a.viewport.GameProbe = a.ctx.GameProbe
	a.registerSlicer()
	if err := vectors.Register(a.ctx, a.shapes); err != nil {
		return err
	}
	if err := gameview.Register(a.ctx.Commands, &a.ctx.Overlay); err != nil {
		return err
	}
	a.ctx.ShowSetting = func(id string) {
		if !a.settings.FocusSetting(id) {
			a.settings.Focus("registry", "")
			a.ctx.Notify(context.LevelWarn, i18n.Note("editor.shell.setting_unavailable", "Setting {id} is unavailable. Check which modules are enabled.", i18n.Str("id", id)))
		}
		a.ws.Focus(projectsettings.ID)
	}
	a.ctx.ShowSettings = func(page string) {
		a.settings.Show(page)
		a.ws.Focus(projectsettings.ID)
	}
	if err := a.ctx.Commands.Register(command.Desc{
		ID: projectsettings.CommandOpen, Name: "Project Settings…", Category: "File", Order: 800,
		Run: func() error {
			a.ctx.Open(context.SettingsAt(""))
			return nil
		},
	}); err != nil {
		return err
	}
	for _, d := range []command.Desc{
		{ID: projectsettings.CommandUndo, Name: "Undo Settings Change", Scope: projectsettings.Scope,
			Shortcut: command.Key(input.KeyZ, command.ModPrimary), Enabled: a.settings.CanUndo,
			Run: func() error { a.settings.Undo(); return nil }},
		{ID: projectsettings.CommandRedo, Name: "Redo Settings Change", Scope: projectsettings.Scope,
			Shortcut: command.Key(input.KeyZ, command.ModPrimary|command.ModShift), Alt: []command.Shortcut{command.Key(input.KeyY, command.ModPrimary)},
			Enabled: a.settings.CanRedo, Run: func() error { a.settings.Redo(); return nil }},
	} {
		if err := a.ctx.Commands.Register(d); err != nil {
			return err
		}
	}
	if err := a.registerWindowCommands(); err != nil {
		return err
	}
	a.initNativeMenu()
	a.describeCommands()
	a.iconCommands()
	a.ws.LoadLayout()

	unlock, other, err := document.AcquireLock(p.Root)
	a.unlock = unlock
	if err != nil {
		a.log.Warn("cannot write the editor lock", log.F("err", err.Error()))
	} else if a.opt.Proxy != nil && other == nil {
		if url, token, err := a.opt.Proxy(); err != nil {
			a.log.Warn("cannot start the proxy for the CLI and outside agents", log.F("err", err.Error()))
		} else if err := document.SetLockProxy(p.Root, url, token); err != nil {
			a.log.Warn("cannot write the proxy address in the editor lock", log.F("err", err.Error()))
		}
	}
	if other != nil {
		a.push(modal{kind: modalLock, lock: *other})
	}
	a.restoreState()
	a.buildState = widgets.DotOK
	if st, ok := session.ReadStatus(p.Root); ok {
		a.buildSeen = st.Time
	}
	if a.ctx.Docs.Active() == nil {
		a.openMainScene()
	}
	for _, rec := range a.ctx.Docs.FindRecovery() {
		a.push(modal{kind: modalRecovery, rec: rec})
	}
	if a.opt.OpenPath != "" {
		if _, err := a.ctx.Docs.Open(a.opt.OpenPath); err != nil {
			a.ctx.Notify(context.LevelError, err.Error())
		}
	}
	if a.opt.NativeNote != "" {
		a.ctx.Notify(context.LevelWarn, a.opt.NativeNote)
	}
	a.firstRun()
	now := e.Platform().Now()
	a.checkAt, a.recoverAt = now+1, now+30
	return nil
}

func assetClickMayRevealInspector(w *workspace.Workspace) bool {
	if w == nil || w.Tree == nil || w.Tree.Maximized() != "" {
		return false
	}
	current := w.Current()
	if current.ID == workspace.Art || current.User && current.Base == workspace.Art {
		// Art follows the selection if the Inspector is already visible, but ordinary browsing must not open it over Layers or change dock tabs.
		return false
	}
	assets := w.Tree.FindPanel(workspace.Assets)
	inspector := w.Tree.FindPanel(workspace.Inspector)
	// Opening a previously closed Inspector can also resize the dock and move the tile between clicks.
	return inspector != 0 && (assets == 0 || assets != inspector)
}

func (a *App) openMainScene() {
	p := a.opt.Project
	if p.MainScene.IsZero() || a.opt.Pipeline == nil {
		return
	}
	rel, ok := a.opt.Pipeline.PathOf(p.MainScene)
	if !ok {
		return
	}
	if _, err := a.ctx.Docs.Open(rel); err != nil {
		a.ctx.Notify(context.LevelError, err.Error())
	}
}

func (a *App) Event(ev platform.Event) {
	a.lastInput = a.eng.Platform().Now()
	a.userActive(ev)
	switch ev.Kind {
	case platform.EvKeyDown:
		a.shiftTap(ev)
		a.paletteKey(ev)
	case platform.EvTextEditing:
		a.ui.SetComposition(ev.Str, int(ev.EditStart))
	case platform.EvTextInput:
		a.ui.SetComposition("", 0)
	case platform.EvWindowFocusGained:
		a.checkAt = 0
		a.clip.invalidate()
	case platform.EvWindowFocusLost:
		a.gameView.Release()
		if a.opt.Code != nil {
			a.opt.Code.FlushAutosave()
		}
	case platform.EvDropFile:
		a.drops = append(a.drops, ev.Str)
		a.dropPos = ev.Mouse.Pos
	case platform.EvDropText:
		if hasExampleScheme(ev.Str) {
			a.drops = append(a.drops, ev.Str)
			a.dropPos = ev.Mouse.Pos
		}
	case platform.EvDropComplete:
		if a.dropExampleLink() {
			a.drops = nil
			break
		}
		if a.dropProject() {
			a.drops = nil
			break
		}
		if len(a.drops) > 0 {
			label := a.drops[0]
			if len(a.drops) > 1 {
				label = "files"
			}
			a.ctx.DnD.External(dnd.Payload{Kind: context.KindFiles, Label: label, Data: a.drops}, a.dropPos)
			a.drops = nil
		}
	case platform.EvSystemTheme:
		if a.prefs.Theme == theme.ModeSystem {
			a.retheme = true
		}
	case platform.EvQuit:
		if !a.quitting && a.ctx.Docs.Dirty() {
			a.eng.CancelQuit()
			a.push(modal{kind: modalQuit})
		}
	}
}

func (a *App) FixedUpdate(float64) {}

func (a *App) Update(dt float64) {
	e := a.eng
	if a.remoteArt != nil {
		a.remoteArt.Update()
	}
	a.ctx.PollAssetPreviews()
	a.invalidateTestResults()
	now := e.Platform().Now()
	ui := a.ui
	ui.Time = now
	a.tickUpdates()
	if a.retheme {
		a.retheme = false
		a.applyTheme()
	}
	var rs render.Stats
	if a.opt.RenderStats != nil {
		rs = a.opt.RenderStats()
	}
	var sc context.ScriptStats
	hasSc := false
	if a.ctx.Scripts != nil {
		sc, hasSc = a.ctx.Scripts.Stats()
	}
	a.profiler.Record(now, e.Stats(), rs, a.play.Stats(), sc, hasSc, a.play.State() != play.Stopped)
	a.play.Tick(e.MainWorld().Time.UnclampedDelta())
	a.ctx.Anim.Tick(float32(dt))
	a.ext.RunTicks()
	a.tickTasks()
	if a.agentP != nil {
		a.agentP.Tick()
	}
	a.syncNativeMenu(now)
	a.showPlayDiff()
	if a.full && !a.play.Captured() {
		a.exitFull()
	}
	in := e.Input()
	switch {
	case ui.ModalActive() || a.playDiff.Active() || a.renameDlg.Active() || a.ws.Dragging() || a.ctx.DnD.Active() || a.play.Captured():
	case ui.Focus() == 0:
		if _, handled := a.ctx.Commands.Dispatch(in, a.ws.Scope(a.ws.Hovered())); !handled {
			a.panelHelp(in)
		}
	default:
		a.globalKeys(in)
	}
	m := e.Metrics()
	size := mathx.Vec2{X: float32(m.LogicalW), Y: float32(m.LogicalH)}
	density := m.Density()
	if a.density > 0 {
		density = a.density
	}
	ui.Begin(in, size, density)
	a.ctx.FocusedPanel = a.ws.Focused()
	a.syncAssetsFolder()
	th := &ui.Theme
	full := mathx.Rect{W: size.X, H: size.Y}
	ui.Rect(full, th.Background)
	frame := services.Frame{UI: ui, DnD: a.ctx.DnD, Now: now}
	if a.full {
		frame.Focused = true
		ui.Region(full)
		a.gameView.Draw(&frame, full)
		ui.PopCursor()
	} else {
		bh := th.BarHeight
		menuH := bh
		if a.native != nil {
			menuH = 0
		}
		tool := float32(0)
		if a.ws.Toolbar() {
			tool = bh
		}
		menuR := mathx.Rect{W: size.X, H: menuH}
		toolR := mathx.Rect{Y: menuH, W: size.X, H: tool}
		bottom := mathx.Rect{Y: size.Y - th.MenuHeight, W: size.X, H: th.MenuHeight}
		body := mathx.Rect{Y: menuH + tool, W: size.X, H: max(0, size.Y-menuH-tool-bottom.H)}
		a.ws.Draw(frame, body)
		if a.play.State() != play.Stopped {
			l := ui.List()
			l.PushLayer(draw.LayerTop)
			l.RectOutline(body, th.PlayTint, 2)
			l.PopLayer()
		}
		a.drawScriptsBanner(body)
		a.drawStatus(bottom)
		if tool > 0 {
			a.drawToolbar(toolR)
		}
		if menuH > 0 {
			a.drawMenuBar(menuR)
		}
		a.drawPulse()
	}
	for _, q := range a.ctx.TakeQuestions() {
		a.modals = append(a.modals, modal{kind: modalAsk, ask: q, vals: append([]string(nil), q.Values...), focus: true})
	}
	a.drawSearch()
	a.drawPalette()
	a.playDiff.Draw(ui)
	a.renameDlg.Draw(ui)
	a.drawScenePicker()
	if a.agentP != nil {
		a.agentP.DrawImageViewer(ui)
	}
	a.drawModals()
	a.ctx.DnD.Frame(ui)
	a.ext.Flush()
	a.list = ui.End()
	a.applyPlatform()
	a.periodic(now)
}

func (a *App) Render(float64) {
	a.ctx.RunRenderHooks()
	if a.list == nil || a.list.Empty() {
		return
	}
	m := a.eng.Metrics()
	v := view.ScreenView(m.PixelW, m.PixelH, m.Density())
	v.Clear = a.ui.Theme.Background
	v.DoClear = true
	v.Label = "editor.ui"
	r := a.opt.Renderer
	white := r.White()
	if f := a.ui.Font(); f != nil && !f.White.IsZero() {
		white = f.White
	}
	f := r.View(v)
	a.list.Flush(f, a.ui.Font(), white, 0)
	f.End()
}

func (a *App) tickTasks() {
	a.thumbs.Begin()
	a.tasks.Tick()
	if a.tasks.WantsRender() {
		a.ctx.OnRender(a.tasks.Render)
	}
}

func (a *App) Previews() *preview.Service {
	return a.thumbs
}

func (a *App) Tasks() *tasks.Queue {
	return a.tasks
}

// Idle reports a frame with nothing to show: Stopped or a pause the editor holds, with no input for a second (D346).
func (a *App) Idle() bool {
	return a.idle()
}

func (a *App) idle() bool {
	now := a.eng.Platform().Now()
	return (a.play.State() == play.Stopped || a.play.Held()) &&
		now-a.lastInput > 1 &&
		!a.ctx.DnD.Active() &&
		!a.ws.Dragging() &&
		!a.tasks.Busy() &&
		a.ui.Captured() == 0 &&
		len(a.modals) == 0
}

// PaceFrame waits outside the render system so pacing is not measured as rendering.
func (a *App) PaceFrame() {
	if !a.opt.Paced {
		return
	}
	target := time.Second / 60
	idle := a.idle()
	if idle {
		target = time.Second / 15
	}
	if el := time.Since(a.lastFrame); el < target {
		name := engine.ZoneFrameWait
		if idle {
			name = engine.ZoneIdleWait
		}
		tr := a.eng.Trace()
		wait := tr.Begin(tr.Zone(name))
		start := time.Now()
		time.Sleep(target - el)
		d := time.Since(start)
		wait.End()
		tr.AddPaceWait(d, idle)
	}
	a.lastFrame = time.Now()
}

func (a *App) Shutdown() {
	if c := a.ctx.SequenceCapture; c != nil {
		c.Close()
	}
	a.closeRecording()
	if a.remoteArt != nil {
		a.remoteArt.StopServer()
	}
	a.ctx.CloseAssetPreviews()
	a.play.Stop()
	a.saveState()
	if err := a.ws.SaveLayout(); err != nil {
		a.log.Warn("cannot save the layout", log.F("err", err.Error()))
	}
	if a.discard {
		if err := a.ctx.Docs.DiscardOpenRecovery(); err != nil {
			a.log.Warn("cannot discard recovery files", log.F("err", err.Error()))
		}
	} else if _, err := a.ctx.Docs.WriteRecovery(); err != nil {
		a.log.Warn("cannot write recovery files", log.F("err", err.Error()))
	}
	a.sceneView.Close()
	a.gameView.Close()
	if a.agentP != nil {
		a.agentP.Close()
	}
	a.tasks.CancelAll()
	a.thumbs.Close()
	if a.unlock != nil {
		a.unlock()
	}
}

func (a *App) requestQuit() {
	if a.ctx.Docs.Dirty() {
		a.push(modal{kind: modalQuit})
		return
	}
	a.quitting = true
	a.eng.Quit()
}

func (a *App) scriptErrors() int {
	if a.ctx.Scripts == nil {
		return 0
	}
	return a.ctx.Scripts.Errors()
}

func (a *App) reportScripts() {
	if a.ctx.Scripts == nil {
		return
	}
	ps, rev := a.ctx.Scripts.Problems()
	if rev == a.problemRev {
		return
	}
	a.problemRev = rev
	errors := 0
	for _, p := range ps {
		fields := []log.Field{log.F("path", p.Path), log.F("line", p.Line), log.F("col", p.Col), log.F("code", p.Code), log.F("package", p.Package)}
		if p.Error {
			errors++
			a.scriptLog.Error(p.Message, fields...)
		} else {
			a.scriptLog.Warn(p.Message, fields...)
		}
	}
	if errors == 0 {
		a.scriptLog.Info("scripts compiled")
		return
	}
	if !a.welcome.Done(hintErrors) {
		a.welcome.Mark(hintErrors)
		a.ctx.Notify(context.LevelInfo, i18n.Note("editor.shell.tip_click_a_problem_in", "Tip: click a problem in the Problems panel to jump to its line, F2 walks through errors"))
	}
}

func (a *App) periodic(now float64) {
	a.pollSession(now)
	if a.restart {
		return
	}
	a.reportScripts()
	if now >= a.welcomeAt {
		a.welcomeAt = now + 0.5
		a.welcome.Tick()
	}
	if now >= a.checkAt {
		a.checkAt = now + 1
		reloaded, conflicts := a.ctx.Docs.CheckExternal()
		for _, id := range reloaded {
			a.ctx.PruneSelectionOf(id)
			if d := a.ctx.Docs.Get(id); d != nil {
				a.ctx.Notify(context.LevelInfo, i18n.Note("editor.shell.reloaded_path", "Reloaded {path}", i18n.Str("path", d.Path)))
			}
		}
		for _, c := range conflicts {
			a.push(modal{kind: modalConflict, doc: c.Doc, path: c.Path, removed: c.Removed})
		}
	}
	if now >= a.recoverAt {
		a.recoverAt = now + 30
		if _, err := a.ctx.Docs.WriteRecovery(); err != nil {
			a.log.Warn("cannot write recovery files", log.F("err", err.Error()))
			if !a.recoveryAlert {
				a.recoveryAlert = true
				a.ctx.Ask(context.Question{
					Title:   i18n.Tr("editor.shell.recovery_write_failed", "Could not save recovery"),
					Message: i18n.Tr("editor.shell.recovery_write_failed_notice", "One or more recovery files could not be updated: {error}. Keep the editor open; recent changes may exist only in memory. Free space or resolve the access problem, or save a copy to another filesystem. Earlier recovery files may be out of date.", i18n.Str("error", err.Error())),
					Buttons: []string{i18n.Tr("editor.shell.recovery_copy_action", "Save recovery copy…"), i18n.Tr("editor.shell.recovery_retry", "Retry recovery"), i18n.Tr("editor.shell.continue_editing", "Continue editing")},
					Then: func(choice int) {
						if choice == 0 {
							a.askRecoveryCopy()
						} else if choice == 1 {
							a.recoveryAlert = false
							a.recoverAt = 0
						}
					},
				})
			}
		} else {
			a.recoveryAlert = false
		}
	}
	a.ws.Tick(now)
	if a.crashesPanel != nil {
		a.crashesPanel.Tick()
	}
	if a.opt.Code != nil {
		a.opt.Code.Tick(now)
	}
	a.updateTitle()
}

func (a *App) Restarting() bool {
	return a.restart
}

func (a *App) Handoff() error {
	if err := a.checkHandoffWork(); err != nil {
		return err
	}
	a.play.Stop()
	// Stop invokes owner-thread callbacks, which may have added newer work.
	if err := a.checkHandoffWork(); err != nil {
		return err
	}
	if err := session.Write(a.opt.Project.Root, a.handoff()); err != nil {
		return err
	}
	a.restart = true
	a.quitting = true
	a.eng.Quit()
	return nil
}

func (a *App) pollSession(now float64) {
	if !a.opt.Supervised || a.restart || now < a.sessionAt {
		return
	}
	a.sessionAt = now + 0.25
	root := a.opt.Project.Root
	if st, ok := session.ReadStatus(root); ok && st.Time.After(a.buildSeen) {
		a.buildSeen = st.Time
		switch st.State {
		case session.StateBuilding:
			a.buildState = widgets.DotBusy
		case session.StateOK:
			a.buildState = widgets.DotOK
			a.ctx.Notify(context.LevelInfo, i18n.Note("editor.shell.native_code_rebuilt_reloading_the", "Native code rebuilt, reloading the editor"))
		default:
			a.buildState = widgets.DotError
			a.log.Error("native build failed", log.F("output", st.Log))
			a.ctx.Notify(context.LevelError, i18n.Note("editor.shell.native_build_failed_the_editor", "Native build failed, the editor keeps the previous build (see Console)"))
		}
	}
	if session.RestartRequested(root) {
		if err := a.Handoff(); err != nil {
			session.ClearRestart(root)
			a.ctx.Notify(context.LevelError, i18n.Note("editor.shell.cannot_hand_off_the_session", "cannot hand off the session: {error}", i18n.Str("error", err.Error())))
		}
	}
}

func (a *App) updateTitle() {
	t := a.opt.Project.Name + " — Aego Editor"
	if d := a.ctx.Docs.Edit(); d != nil {
		name := path.Base(d.Path)
		if d.Dirty() {
			name += "*"
		}
		switch a.play.State() {
		case play.Playing:
			name += " [Play]"
		case play.Paused:
			name += " [Paused]"
		}
		t = name + " — " + t
	}
	if a.native != nil && a.opt.Supervised {
		switch a.buildState {
		case widgets.DotBusy:
			t += " — native building"
		case widgets.DotError:
			t += " — Native API is stale"
		}
	}
	if a.opt.NativeNote != "" {
		t += " — native code not built"
	}
	if t != a.title {
		a.title = t
		a.eng.Window().SetTitle(t)
	}
}

var _ services.Prefabs = (*prefabs.Service)(nil)

func (a *App) settingItems() []search.Item {
	refs := a.settings.Index()
	out := make([]search.Item, len(refs))
	for i, r := range refs {
		out[i] = search.Item{Label: r.Label, Detail: r.Detail, Keywords: r.Keywords, Run: func() {
			a.settings.FocusRef(r)
			a.ws.Focus(projectsettings.ID)
		}}
	}
	return out
}

func (a *App) ReconfigureSettings() error {
	if a.play.State() == play.Stopped || a.opt.Modules == nil {
		return nil
	}
	ctx := &module.AttachContext{World: a.play.World(), Scene: a.play.Scene(), Log: a.opt.Log, Editor: true, Play: true}
	return a.opt.Modules.Reconfigure(ctx)
}

func (a *App) appliedSettings() string {
	if a.play.State() == play.Stopped || a.opt.Modules == nil {
		return ""
	}
	a.play.Invalidate("settings changed during Play")
	return i18n.Tr("editor.projectsettings.applied_live", "live settings applied, other changes take effect on the next Play")
}

func (a *App) viewable(k asset.ArtifactKind) bool {
	_, ok := a.ctx.AssetViews[string(k)]
	return ok
}

func (a *App) audition(id ids.AssetID, toggle bool) (bool, bool) {
	if a.opt.Pipeline == nil || len(a.ctx.AssetPlayers) == 0 {
		return false, false
	}
	e, ok := a.opt.Pipeline.Entry(id)
	if !ok {
		return false, false
	}
	key := string(e.Kind)
	if e.Kind == asset.ArtData && a.data != nil {
		if key, ok = a.data.TypeOf(id); !ok {
			return false, false
		}
	}
	pl, ok := a.ctx.AssetPlayers[key]
	if !ok {
		return false, false
	}
	playing := pl.Playing(a.ctx) == id
	if toggle {
		if playing {
			pl.Stop(a.ctx)
		} else if err := pl.Play(a.ctx, id); err != nil {
			a.ctx.Notify(context.LevelError, err.Error())
		}
		playing = pl.Playing(a.ctx) == id
	}
	return playing, true
}

func (a *App) assetView(id ids.AssetID) bool {
	if a.opt.Pipeline == nil {
		return false
	}
	e, ok := a.opt.Pipeline.Entry(id)
	if !ok {
		if builtin, exists := asset.LookupBuiltin(id); exists {
			e.ID, e.Name, e.Kind = id, builtin.Name, builtin.Kind
		} else {
			return false
		}
	}
	fn, ok := a.ctx.AssetViews[string(e.Kind)]
	if !ok {
		if e.Kind == asset.ArtData {
			return false
		}
		d, err := a.ctx.DocumentForAsset(id)
		if err != nil {
			widgets.LabelWrapped(a.ctx.UI, err.Error(), true)
			return true
		}
		a.readOnlyAssetView(d)
		return true
	}
	fn(a.ctx, id)
	return true
}

func (a *App) openTable(id ids.AssetID) {
	if err := a.tablePanel.Open(id); err != nil {
		a.ctx.Notify(context.LevelError, err.Error())
		return
	}
	a.ws.Focus(datatable.ID)
}

// SetDensity lays the editor out as on a screen with this pixel density; 0 follows the window. Tests use it for UI scale 2.
func (a *App) SetDensity(d float32) {
	a.density = d
}

func (a *App) ConsoleMessages() []services.ConsoleMessage {
	entries := a.consoleSink.Snapshot(nil)
	if len(entries) > 200 {
		entries = entries[len(entries)-200:]
	}
	out := make([]services.ConsoleMessage, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Message())
	}
	return out
}
