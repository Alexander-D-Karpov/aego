package edit

import (
	"errors"
	"os"
	"os/signal"
	"runtime/debug"
	"runtime/pprof"
	"time"

	"go.akarpov.ru/aego/app"
	"go.akarpov.ru/aego/app/agentui/backend"
	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/app/assembly/editors"
	"go.akarpov.ru/aego/app/crash"
	"go.akarpov.ru/aego/app/edit/agentbridge"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/editor/shell"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/sdk"
)

var ErrRestart = errors.New("editor restart requested")

type Config struct {
	MetricsReceiver stats.Receiver
	Headless        bool
	Hidden          bool
	Debug           bool
	Frames          int
	Width           int
	Height          int
	NoWatch         bool
	Supervised      bool
	CPUProfile      string
	Recent          string
	Profile         string
	Logger          *log.Logger
	Catalog         assembly.Catalog

	OpenPath    string
	NativeNote  string
	LauncherTab string
	reviewRoot  string
	// ExampleLink is an untrusted OS protocol request. The launcher displays the parsed HTTPS origin and waits for confirmation before any network IO.
	ExampleLink string
	// RemoteProject is set by the confirmed remote-example launcher.
	RemoteProject bool
	// AgentBackend overrides the saved provider for tests/replay; headless nil means no panel.
	AgentBackend backend.Backend
}

type docAttach struct {
	id     document.ID
	scene  *scene.Scene
	detach func()
}

type driver struct {
	*shell.App
	s *Session
}

func (d *driver) Update(dt float64) {
	d.s.tickDebugTest()
	d.s.syncDocs()
	d.s.spike()
	if d.s.Engine.FrameNumber() > 1 {
		frame := d.s.Engine.Stats()
		d.s.Metrics.Duration(stats.FrameWork, time.Duration((frame.UpdateTime+frame.RenderTime)*float64(time.Second)))
	}
	d.App.Update(dt)
}

type Session struct {
	Metrics     *stats.Diagnostics
	closing     bool
	cancelTests func()
	debugTest   *debugTest
	*app.Host
	App     *shell.App
	Scripts *scriptHost
	cfg     Config
	log     *log.ChannelLogger
	stop    func()
	unsub   func()
	docs    []docAttach
	driver  *driver
	mods    []sdk.Module
	bridge  *agentbridge.Bridge

	ring       *crash.Ring
	crashScene bool
	spikeMs    float64
	lastSpike  float64
}

func Run(p *project.Project, cfg Config, mods ...sdk.Module) error {
	shotsDir := os.Getenv(EnvShots)
	cfg = screenshotConfig(cfg, shotsDir)
	if cfg.CPUProfile != "" {
		f, err := os.Create(cfg.CPUProfile)
		if err != nil {
			return err
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			f.Close()
			return err
		}
		defer func() {
			pprof.StopCPUProfile()
			f.Close()
		}()
	}
	s, err := Open(p, cfg, mods...)
	if err != nil {
		return err
	}
	defer func() {
		if rec := recover(); rec != nil {
			s.crash("panic", "editor", rec, debug.Stack(), "")
			panic(rec)
		}
	}()
	if shotsDir != "" {
		return s.shots(shotsDir)
	}
	if err := s.Run(); err != nil {
		return err
	}
	if s.App.Restarting() {
		return ErrRestart
	}
	return nil
}

func Open(p *project.Project, cfg Config, mods ...sdk.Module) (*Session, error) {
	if cfg.RemoteProject && p.Native {
		return nil, errors.New(i18n.Tr("launcher.remote.native_blocked", "Remote examples cannot start a native Go project."))
	}
	platform.SetAppMetadata(platform.AppMetadata{Name: "Aego Editor", Version: engine.Version, Identifier: "ru.akarpov.aego.editor"})
	if cfg.Width <= 0 {
		cfg.Width = 1600
	}
	if cfg.Height <= 0 {
		cfg.Height = 900
	}
	start := time.Now()
	if cfg.RemoteProject {
		cfg.MetricsReceiver = nil
	}
	metrics := stats.NewDiagnostics(engine.Version, p.GameVersion, cfg.MetricsReceiver)
	metrics.Count(stats.Launch)
	made, dirsErr := p.EnsureDirs()
	cat := cfg.Catalog
	if cat == nil {
		cat = editors.With(builtin.Default())
	}
	h, err := app.Build(p, app.Config{
		Diagnostics: metrics,
		Engine: engine.Config{
			Title:    p.Name + " — Aego Editor",
			Width:    cfg.Width,
			Height:   cfg.Height,
			Headless: cfg.Headless,
			Hidden:   cfg.Hidden,
			Debug:    cfg.Debug,
			AppID:    p.Module + ".editor",
			Trace:    true,
		},
		Logger:                cfg.Logger,
		Debug:                 cfg.Debug,
		LoopScope:             engine.ScopeFrame,
		LocateBindings:        true,
		Docs:                  true,
		Editor:                true,
		Catalog:               cat,
		Profile:               cfg.Profile,
		NoExternalImportTools: cfg.RemoteProject,
	}, sdk.AdaptAll(mods)...)
	if err != nil {
		return nil, err
	}
	s := &Session{Host: h, Metrics: metrics, cfg: cfg, log: h.Log.With(shell.ChannelEditor)}
	loadMessages(h.Modules, s.log)
	i18n.Default().SetDev(cfg.Debug)
	s.mods = mods
	s.ring = crash.NewRing(500)
	h.Log.AddSink(s.ring)
	if st, ok := module.SectionValue[base.Settings](h.Sections, base.Section); ok {
		s.crashScene, s.spikeMs = st.CrashScene, st.SpikeMs
	}
	recordWorker := crash.WorkerHandler(p.Root, "")
	h.Engine.Jobs().SetPanicHandler(func(v any, stack []byte) { metrics.Count(stats.WorkerPanic); recordWorker(v, stack) })
	touchRecent(cfg, p.Root, p.Name, s.log)
	s.Scripts = &scriptHost{
		bindings: h.Bindings,
		schema:   h.Types.Schema(),
		pipeline: h.Pipeline,
		importer: app.ScriptImporter(h.Importers),
		ws:       h.Workspace,
		log:      h.Log,
		modules:  h.Modules,
		fault:    s.fault,
		panicked: s.scriptPanic,
	}
	lang := langsvc.New(h.Workspace, h.Engine.Jobs())
	if p.Native {
		lang.SetNativeRoot(p.NativeDir())
	}
	if err := s.Scripts.Reload(); err != nil {
		s.log.Error("cannot publish script types", log.F("err", err.Error()))
	}
	s.unsub = h.Loader.Subscribe(func(r asset.Reloaded) {
		if r.Kind != asset.ArtScript {
			return
		}
		if err := s.Scripts.Reload(); err != nil {
			s.log.Error("cannot publish script types", log.F("err", err.Error()))
		}
	})
	s.App = shell.New(shell.Options{
		Diagnostics:     metrics,
		Project:         p,
		Pipeline:        h.Pipeline,
		Loader:          h.Loader,
		Types:           h.Types,
		Renderer:        h.Renderer,
		Log:             h.Log,
		Modules:         h.Modules,
		Sections:        h.Sections,
		Problems:        h.Problems,
		Settings:        h.Settings,
		Hooks:           h.Modules.Editor,
		RenderStats:     h.RenderStats,
		Supervised:      cfg.Supervised,
		Paced:           !cfg.Headless,
		Scripts:         s.Scripts,
		Code:            scripteditor.NewHost(lang),
		CreatedDirs:     made,
		Help:            h.Docs,
		RunSnippet:      snippets(),
		DirsErr:         dirsErr,
		NewProject:      func(dir, template string) (string, error) { return CreateProject(dir, template, "", "") },
		Relaunch:        Relaunch,
		OpenExampleLink: OpenExampleLink,
		OpenPath:        cfg.OpenPath,
		NativeNote:      cfg.NativeNote,
		InspectScenario: s.inspectScenario,
		RunTests:        s.runTests,
		StopDebugTest:   s.stopDebugTest,
		Recent:          cfg.Recent,
		PrefsDir:        prefsDir(cfg),
		LogsDir:         LogsDir(),
		Crash:           func(where string, rec any, stack []byte) { s.crash("panic", where, rec, stack, "") },
		Exporter: newExporter(p, h.Pipeline, metrics, func() []string {
			if s.App != nil {
				return s.App.Context().Docs.DirtyPaths()
			}
			return nil
		}),
		Agent:   s.agentHost(cfg),
		Proxy:   s.startProxy,
		Updates: s.updates(cfg),
	})
	s.driver = &driver{App: s.App, s: s}
	metrics.Duration(stats.Load, time.Since(start))
	return s, nil
}

func (s *Session) attachedTo(d *document.SceneDocument) bool {
	for _, a := range s.docs {
		if a.id == d.ID && a.scene == d.Scene() {
			return true
		}
	}
	return false
}

func live(docs []*document.SceneDocument, a docAttach) bool {
	for _, d := range docs {
		if d.ID == a.id && d.Scene() == a.scene {
			return true
		}
	}
	return false
}

func (s *Session) syncDocs() {
	ctx := s.App.Context()
	if ctx == nil || s.Modules == nil {
		return
	}
	docs := ctx.Docs.Docs()
	n := 0
	for _, a := range s.docs {
		if live(docs, a) {
			s.docs[n] = a
			n++
			continue
		}
		a.detach()
	}
	s.docs = s.docs[:n]
	for _, d := range docs {
		if s.attachedTo(d) {
			continue
		}
		det, err := s.Modules.Attach(&module.AttachContext{World: s.Engine.MainWorld(), Scene: d.Scene(), Log: s.Log, Editor: true})
		if err != nil {
			s.log.Error("modules could not attach to the scene", log.F("path", d.Path), log.F("err", err.Error()))
			det = func() {}
		}
		s.docs = append(s.docs, docAttach{id: d.ID, scene: d.Scene(), detach: det})
	}
}

func (s *Session) applyBatch(b *pipeline.Batch) {
	if ctx := s.App.Context(); ctx != nil {
		ctx.ApplyBatch(b)
		return
	}
	for id := range b.Failed {
		s.Loader.RejectSource(id)
	}
	if len(b.Imported) > 0 {
		if err := s.Loader.Swap(b.Imported, s.Pipeline.Artifacts()); err != nil {
			s.log.Error("hot reload failed, keeping the previous assets", log.F("err", err.Error()))
			return
		}
	}
	for _, id := range b.Removed {
		s.Loader.Drop(id)
	}
}

func (s *Session) Step() bool {
	return s.Engine.Step(s.driver)
}

func (s *Session) Run() error {
	defer s.Close()
	if !s.cfg.NoWatch && s.cfg.Frames == 0 {
		stop, err := s.Pipeline.WatchOnMain(150*time.Millisecond, s.Engine.Jobs().OnMain, s.applyBatch)
		if err != nil {
			return err
		}
		s.stop = stop
	}
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	go func() {
		if _, ok := <-interrupts; ok {
			s.Engine.Jobs().OnMain(s.Engine.Quit)
		}
	}()
	if s.cfg.Frames > 0 {
		for i := 0; i < s.cfg.Frames; i++ {
			if !s.Engine.Step(s.driver) {
				break
			}
		}
		return s.Engine.Close()
	}
	return s.Engine.Run(s.driver)
}

func (s *Session) Close() {
	s.closing = true
	if s.Metrics != nil {
		s.Metrics.Enable(false)
	}
	s.stopDebugTest()
	for _, pr := range i18n.Default().TakeProblems() {
		s.log.Warn(pr.Message, log.F("code", pr.Code), log.F("key", pr.Key))
	}
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	if s.unsub != nil {
		s.unsub()
		s.unsub = nil
	}
	for i := len(s.docs) - 1; i >= 0; i-- {
		s.docs[i].detach()
	}
	s.docs = nil
	if s.bridge != nil {
		s.bridge.Close()
		s.bridge = nil
	}
	if s.App != nil {
		if closer, ok := s.App.AgentExporter().(interface{ Close() }); ok {
			closer.Close()
		}
	}
	s.Host.Close()
}
