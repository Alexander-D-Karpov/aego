package player

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/app/crash"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/rng"
	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/engine/recorder"
	"go.akarpov.ru/aego/engine/settings"
	inputmod "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/savegame/save"
	scriptsystems "go.akarpov.ru/aego/modules/scripting/systems"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/render"
	renderhost "go.akarpov.ru/aego/render/host"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/frame"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/script/bind"
	scriptruntime "go.akarpov.ru/aego/script/runtime"
	"go.akarpov.ru/aego/vfs"
	"go.akarpov.ru/aego/vfs/exportfs"
	"go.akarpov.ru/aego/vfs/osfs"
)

const (
	inputService = "input.service"
	WindowedMode = "windowed"
	FullMode     = "fullscreen"
)

type Config struct {
	Diagnostics       *stats.Diagnostics
	Data              string
	Profile           string
	Window            string
	Scene             string
	LogFile           string
	Trace             string
	Tracing           bool
	Replay            string
	ReplayData        []byte
	Probe             bool
	ObserveCheckpoint string
	MemProfile        bool
	Headless          bool
	Hidden            bool
	Frames            int
	FrameTime         float64
	Debug             bool
	scriptStep        bool
	checkWindow       bool
	Seed              uint64
	NoProfile         bool
	Logger            *log.Logger
	Bundle            *Bundle
}

type Player struct {
	Data     *bundle.Data
	Engine   *engine.Engine
	Loader   *loader.Loader
	Renderer *render.Renderer
	Types    *scene.Types
	Bindings *bind.Registry
	Modules  *module.Manifest
	Sections *module.Sections
	Settings *settings.Store
	Problems *problems.Service
	Scripts  *scriptruntime.Runtime
	Scene    *scene.Scene
	Runner   *frame.Runner
	Log      *log.Logger

	cfg        Config
	log        *log.ChannelLogger
	diskData   string
	sceneID    ids.AssetID
	detach     func()
	unrec      func()
	ring       *crash.Ring
	profileDir string
	profileErr error
	crashDir   string
	crashScene bool
	closers    []func()
	closed     bool
	sampler    sampler
	checkpoint *CheckpointObservation
	memStart   map[[32]uintptr]memCount
	allocs     *AllocReport
	capture    captureState
}

type driver struct {
	p *Player
}

func (driver) Init(*engine.Engine) error { return nil }
func (d driver) Event(ev platform.Event) { d.p.sampler.event(ev) }
func (driver) FixedUpdate(float64)       {}
func (d driver) Update(float64) {
	d.p.sampler.frame(d.p.Engine.MainWorld())
	d.p.markWindow()
	if m := d.p.cfg.Diagnostics; m != nil && d.p.Engine.FrameNumber() > 1 {
		f := d.p.Engine.Stats()
		m.Duration(stats.FrameWork, time.Duration((f.UpdateTime+f.RenderTime)*float64(time.Second)))
	}
}
func (driver) Render(float64) {}
func (driver) Shutdown()      {}

// Mount opens a game data directory. Unmount bundle.Scheme when its player or inspection session closes to release the native archive descriptor.
func Mount(dir string) (*bundle.Data, *vfs.VFS, error) { return mount(dir, nil) }
func mount(dir string, m *stats.Diagnostics) (*bundle.Data, *vfs.VFS, error) {
	f, err := os.Open(filepath.Join(dir, bundle.ManifestFile))
	if err != nil {
		return nil, nil, errs.Wrap(err, errs.AssetNotMounted, "the game data has no manifest").With(log.F("dir", dir))
	}
	keep := false
	defer func() {
		if !keep {
			f.Close()
		}
	}()
	raw, err := io.ReadAll(io.LimitReader(f, bundle.MaxManifestBytes+1))
	if err != nil {
		return nil, nil, errs.Wrap(err, errs.VFSIO, "cannot read the game manifest").With(log.F("dir", dir))
	}
	d, err := bundle.DecodeData(raw, bundle.ManifestFile)
	if err != nil {
		return nil, nil, err
	}
	if d.Archive != "" || len(d.Packages) > 0 {
		var lease io.Closer
		if len(d.Packages) > 0 {
			// Keep the manifest pinned through the last VFS reader, including lazy archives.
			if err := osfs.LockShared(f); err != nil {
				return nil, nil, errs.Wrap(err, errs.AssetNotMounted, "cannot lease game packages")
			}
			st, err := f.Stat()
			current, lookup := os.Stat(filepath.Join(dir, bundle.ManifestFile))
			if err != nil || lookup != nil || !os.SameFile(st, current) {
				return nil, nil, errs.New(errs.AssetNotMounted, "game packages changed while opening")
			}
			lease = f
		}
		d, files, err := mountArchiveFile(d, dir, m, lease)
		keep = lease != nil && err == nil
		return d, files, err
	}
	files := map[string]int64{}
	prefix := bundle.Scheme + "://"
	d.Index.Each(func(e *asset.Entry) {
		for _, a := range e.Artifacts {
			if rel, ok := strings.CutPrefix(a.Path, prefix); ok {
				files[rel] = a.Size
			}
		}
	})
	v, err := vfs.New(vfs.Mount{Scheme: bundle.Scheme, Source: exportfs.New(dir, files), ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	return d, v, nil
}

func Open(cfg Config, mods ...module.Module) (*Player, error) {
	start := time.Now()
	cfg.Diagnostics.Count(stats.Launch)
	p := &Player{cfg: cfg, Runner: frame.New(), ring: crash.NewRing(500)}
	if err := p.build(mods); err != nil {
		p.Close()
		return nil, err
	}
	cfg.Diagnostics.Duration(stats.Load, time.Since(start))
	return p, nil
}

func (p *Player) build(mods []module.Module) error {
	data, files, err := p.mount()
	if err != nil {
		return err
	}
	// The mount now owns the archive reader or the downloaded files.
	if p.cfg.Bundle == nil {
		p.diskData = p.cfg.Data
	}
	p.cfg.Bundle = nil
	p.closers = append(p.closers, func() { files.Unmount(bundle.Scheme) })
	p.Data = data
	if data.Release() && (p.cfg.Debug || p.cfg.scriptStep) {
		return errs.New(errs.EngineConfig, "debug mode requires a Development or Debug export")
	}
	if data.Profile == bundle.Debug {
		p.cfg.Debug = true
	}
	g := &data.Game
	if !p.cfg.NoProfile {
		p.profileDir, p.profileErr = platform.ProfileDir(g.ApplicationID(), p.cfg.Profile)
		if p.profileErr == nil && hostFiles {
			p.crashDir = filepath.Join(p.profileDir, "crash")
		}
	}
	if err := p.logger(); err != nil {
		return err
	}
	p.log = p.Log.With(log.Engine)
	ecfg := engine.Config{
		Title:             g.Window.Title,
		Width:             g.Window.Width,
		Height:            g.Window.Height,
		Headless:          p.cfg.Headless,
		HeadlessFrameTime: p.cfg.FrameTime,
		FixedFrameTime:    p.cfg.FrameTime,
		Hidden:            p.cfg.Hidden,
		Debug:             p.cfg.Debug,
		AppID:             g.ApplicationID(),
		Trace:             p.cfg.Trace != "" || p.cfg.Tracing,
		Seed:              p.cfg.Seed,
		ResRoot:           p.cfg.Data,
	}
	rmod := renderhost.New(render.Options{MaxSprites: 65536})
	builder := engine.NewBuilder(ecfg).WithLogger(p.Log).Use(rmod)
	if p.Types, err = assembly.NewTypes(); err != nil {
		return err
	}
	p.Bindings = bind.New()
	if err = frame.Register(builder.Registry()); err != nil {
		return err
	}
	if p.Modules, err = builtin.Runtime().Load(p.Types, p.Bindings, assembly.Options{Seed: p.cfg.Seed}, mods...); err != nil {
		return err
	}
	if p.Sections, err = p.Modules.LoadSections(g.Block, bundle.CoreBlocks...); err != nil {
		return err
	}
	if ts, ok := module.SectionValue[base.Settings](p.Sections, base.Section); ok {
		builder.Configure(ts.Apply)
		p.crashScene = ts.CrashScene
	}
	builder.Use(p.Modules.Engine())
	if err = p.Types.Schema().Freeze(); err != nil {
		return err
	}
	if err = scriptsystems.Freeze(p.Bindings, p.Types.Schema()); err != nil {
		return errs.Wrap(err, errs.EngineModule, "script bindings are invalid")
	}
	if p.Engine, err = builder.Build(); err != nil {
		return err
	}
	if p.cfg.Probe {
		p.Engine.SetPhaseAllocs(true)
		p.Engine.SetLockstep(true)
	}
	p.monitorWorkers()
	p.Renderer = rmod.Renderer()
	p.sampler.render = rmod.Stats
	p.Loader = loader.New(p.Engine.GPU(), p.Renderer.Textures(), p.Log)
	p.Loader.SetMaterials(p.Renderer.Materials())
	if err = p.Loader.Mount(data.Index, files); err != nil {
		return err
	}
	if data.Generation != "" {
		p.Engine.SetView(engine.ContentSetID, data.ContentSet())
	}
	p.Engine.SetService(loader.ServiceID, p.Loader)
	p.Engine.SetService(renderhost.ServiceID, p.Renderer)
	p.Problems = problems.New()
	p.Problems.Add(rmod.ShaderProblems())
	p.Problems.Add(p.Modules.AssetProblems(p.Types.Schema(), p.Loader))
	p.Engine.SetService(problems.ServiceID, p.Problems)
	if p.Settings, err = p.Modules.NewSettings(); err != nil {
		return err
	}
	p.Settings.SetNames(p.Sections.Names)
	p.Engine.SetService(settings.ServiceID, p.Settings)
	p.Engine.OnClose(p.Modules.Shutdown)
	if err = p.Modules.Init(&module.InitContext{Engine: p.Engine, Assets: p.Loader, Log: p.Log, Sections: p.Sections, Problems: p.Problems, Settings: p.Settings}); err != nil {
		return err
	}
	if err = p.Settings.ValidateDependencies(); err != nil {
		return err
	}
	p.Settings.Freeze()
	p.Settings.LoadProject(g.Defaults, bundle.ManifestFile)
	p.loadProfile()
	p.Problems.Add(p.Settings.Problems())
	p.Settings.Start()
	p.applyWindow()
	for _, w := range p.Modules.Warnings {
		p.log.Warn(w)
	}
	p.log.Info("game started", log.F("game", g.Name), log.F("version", g.Version), log.F("app", g.ApplicationID()), log.F("profile", data.Profile), log.F("data", p.cfg.Data))
	return p.start()
}

func (p *Player) logger() error {
	if p.cfg.Logger != nil {
		p.Log = p.cfg.Logger
		p.Log.AddSink(p.ring)
		return nil
	}
	p.Log = log.New(log.FuncSink(func(log.Record) {}))
	release := p.Data.Release()
	if !release || p.cfg.Debug || !hostFiles {
		p.Log.AddSink(log.NewTextSink(os.Stderr))
	}
	path := p.cfg.LogFile
	if path == "" && release && p.profileDir != "" && hostFiles {
		path = filepath.Join(p.profileDir, "logs", "game.log")
	}
	if path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return errs.Wrap(err, errs.VFSIO, "cannot create the log directory").With(log.F("path", path))
		}
		f, err := os.Create(path)
		if err != nil {
			return errs.Wrap(err, errs.VFSIO, "cannot create the log file").With(log.F("path", path))
		}
		p.Log.AddSink(log.NewTextSink(f))
		p.closers = append(p.closers, func() { f.Close() })
	}
	level := log.Info
	if p.cfg.Debug {
		level = log.Debug
	}
	p.Log.SetLevel(level)
	p.Log.AddSink(p.ring)
	return nil
}

func (p *Player) loadProfile() {
	if p.cfg.NoProfile {
		return
	}
	if p.profileErr != nil {
		p.log.Warn("player settings are not saved", log.F("err", p.profileErr.Error()))
		return
	}
	path := filepath.Join(p.profileDir, platform.ProfileFile)
	p.Engine.SetService(persistence.StoreID, save.NewStore(filepath.Join(p.profileDir, "saves")))
	data, err := platform.ReadProfile(path)
	if err != nil {
		p.log.Warn("cannot read the player settings", log.F("path", path), log.F("err", err.Error()))
	}
	if lerr := p.Settings.LoadProfile(data, path); lerr != nil && len(data) > 0 {
		_ = platform.WriteProfile(path+".bad", data)
		p.log.Warn("the player settings are damaged, a copy is kept as settings.aetext.bad", log.F("path", path))
	}
	p.Settings.SetPersist(func(b []byte) error { return platform.WriteProfile(path, b) })
}

func (p *Player) applyWindow() {
	if p.cfg.Window == "" {
		return
	}
	d, ok := p.Engine.Window().(platform.Displayer)
	if !ok {
		return
	}
	mode := platform.Windowed
	size := platform.DisplayMode{W: p.Data.Game.Window.Width, H: p.Data.Game.Window.Height}
	if p.cfg.Window == FullMode {
		mode, size = platform.Fullscreen, platform.DisplayMode{}
	}
	if err := d.SetWindowMode(mode, d.WindowDisplay(), size); err != nil {
		p.log.Warn("cannot apply the window mode from the command line", log.F("mode", p.cfg.Window), log.F("err", err.Error()))
	}
}

func (p *Player) start() error {
	p.Engine.SetView(frame.ServiceID, p.Runner)
	p.Scripts = scriptruntime.New(scriptruntime.Options{Bindings: p.Bindings, Schema: p.Types.Schema(), Log: p.Log, OnFault: p.fault, OnPanic: p.scriptPanic})
	mods, err := loadScripts(p.Loader, p.Data.Profile, p.cfg.scriptStep)
	if err != nil {
		return err
	}
	if err := p.Scripts.Link(mods); err != nil {
		return err
	}
	if p.cfg.scriptStep {
		attachSteps(p)
	}
	p.Engine.SetService(scriptruntime.ServiceID, p.Scripts)
	p.Engine.SetView(persistence.HostID, p)
	id, err := p.startScene()
	if err != nil {
		return err
	}
	p.sceneID = id
	s, err := p.loadScene()
	if err != nil {
		return err
	}
	p.Scene = s
	w := p.Engine.MainWorld()
	w.Recorder = recorder.New(4096)
	if p.cfg.Seed != 0 {
		w.Random = rng.New(p.cfg.Seed)
	}
	p.bindScene()
	if err := p.Scripts.Instantiate(p.Scene); err != nil {
		return err
	}
	if err := p.attach(); err != nil {
		return err
	}
	return p.replay()
}

func (p *Player) bindScene() {
	if p.unrec != nil {
		p.unrec()
	}
	p.unrec = frame.Record(p.Scene, p.Engine.MainWorld().Recorder)
	p.Runner.Bind(p.Scene, p.Renderer, p.Loader)
	p.Engine.SetService(scene.ServiceID, p.Scene)
}

func (p *Player) attach() error {
	if p.detach != nil {
		p.detach()
		p.detach = nil
	}
	d, err := p.Modules.Attach(&module.AttachContext{World: p.Engine.MainWorld(), Scene: p.Scene, Log: p.Log, Play: true})
	if err != nil {
		return err
	}
	p.detach = d
	if p.cfg.ObserveCheckpoint != "" {
		return p.watchCheckpoint(d)
	}
	return nil
}

func (p *Player) startScene() (ids.AssetID, error) {
	s := strings.TrimSpace(p.cfg.Scene)
	if s == "" {
		if p.Data.Game.MainScene.IsZero() {
			return ids.AssetID{}, errs.New(errs.AssetNotFound, "the game has no start scene")
		}
		return p.Data.Game.MainScene, nil
	}
	if id, err := ids.ParseAssetID(s); err == nil {
		return id, nil
	}
	want := strings.TrimSuffix(filepath.ToSlash(s), ".aescene")
	var found ids.AssetID
	p.Data.Index.Each(func(e *asset.Entry) {
		if found.IsZero() && e.Kind == asset.ArtScene && (e.Name == want || strings.TrimSuffix(e.Source, ".aescene") == want) {
			found = e.ID
		}
	})
	if found.IsZero() {
		return ids.AssetID{}, errs.New(errs.AssetNotFound, "the game data has no scene "+s)
	}
	return found, nil
}

func (p *Player) sceneName() string {
	if e, ok := p.Data.Index.Lookup(p.sceneID); ok && e.Source != "" {
		return e.Source
	}
	return p.sceneID.String()
}

func (p *Player) loadScene() (*scene.Scene, error) {
	src, ok := p.Loader.Scene(p.sceneID)
	if !ok {
		return nil, errs.New(errs.AssetNotFound, "the scene is not in the game data", log.F("asset", p.sceneID.String()))
	}
	s, report, err := sceneio.Load(src, p.sceneName(), p.Types, p.Loader, sceneio.LoadOptions{KeepIDs: true})
	if err != nil {
		return nil, err
	}
	for _, w := range report.Warnings {
		p.log.Warn("scene warning", log.F("path", w.Path), log.F("line", w.Pos.Line), log.F("msg", w.Msg))
	}
	for _, u := range report.Unknown {
		p.log.Warn("unknown component preserved", log.F("type", u))
	}
	return s, nil
}

func (p *Player) replay() error {
	data, from := p.cfg.ReplayData, "page"
	if data == nil {
		if p.cfg.Replay == "" {
			return nil
		}
		var err error
		if data, err = os.ReadFile(p.cfg.Replay); err != nil {
			return errs.Wrap(err, errs.VFSIO, "cannot read the input recording").With(log.F("path", p.cfg.Replay))
		}
		from = p.cfg.Replay
	}
	svc, ok := engine.ServiceOf[*inputmod.Service](p.Engine.MainWorld(), inputService)
	if !ok {
		return errs.New(errs.EngineModule, "the input module is not attached, the recording cannot be replayed")
	}
	meta, err := svc.Replay(data)
	if err != nil {
		return err
	}
	p.log.Info("replaying input", log.F("from", from), log.F("project", meta.Project), log.F("seed", meta.Seed))
	return nil
}

func (p *Player) SceneID() ids.AssetID {
	return p.sceneID
}

func (p *Player) savedScenePackage(id ids.AssetID) (bundle.Package, bool) {
	if entry, ok := p.Data.Index.Lookup(id); ok && !entry.Missing {
		if a, ok := entry.Artifact(asset.ArtScene); ok {
			name := strings.TrimPrefix(a.Path, bundle.Scheme+"://")
			for _, pkg := range p.Data.Packages {
				if slices.Contains(pkg.Paths, name) {
					return pkg, true
				}
			}
		}
	}
	return bundle.Package{}, false
}

func (p *Player) missingSavePackage(id ids.AssetID, pkg bundle.Package) error {
	return errs.New(errs.AssetNotMounted, "saved scene unavailable, install or repair the matching package and retry", log.F("package", pkg.ID), log.F("archive", pkg.Archive), log.F("generation", p.Data.Generation), log.F("asset", id.String()))
}

func (p *Player) CheckSaveScene(id ids.AssetID) error {
	pkg, ok := p.savedScenePackage(id)
	if !ok {
		return errs.New(errs.AssetNotFound, "keep this slot for its original chapter, restore the previous build or choose another slot", log.F("asset", id.String()))
	}
	if p.diskData != "" {
		st, err := os.Lstat(filepath.Join(p.diskData, pkg.Archive))
		if err != nil || !st.Mode().IsRegular() || st.Size() != pkg.Size {
			return p.missingSavePackage(id, pkg)
		}
	}
	return nil
}

func (p *Player) LoadScene(id ids.AssetID) error {
	if id.IsZero() {
		return errs.New(errs.AssetNotFound, "the save names no scene")
	}
	if _, ok := p.Loader.RetryScene(id); !ok {
		if pkg, ok := p.savedScenePackage(id); ok {
			return p.missingSavePackage(id, pkg)
		}
		return errs.New(errs.AssetNotFound, "the saved scene is not in this build, restore a compatible game version and retry", log.F("asset", id.String()))
	}
	prev := p.sceneID
	p.sceneID = id
	s, err := p.loadScene()
	if err != nil {
		p.sceneID = prev
		return err
	}
	p.Scene = s
	p.bindScene()
	if err := p.Scripts.Instantiate(s); err != nil {
		p.log.Error("scripts could not start on the loaded scene", log.F("err", err.Error()))
	}
	return p.attach()
}

// Step advances a single frame with the same driver used by Run. The caller owns Close.
func (p *Player) Step() bool {
	return p.Engine.Step(driver{p: p})
}

func (p *Player) Run() (err error) {
	defer p.Close()
	defer func() {
		if e := p.finishCapture(); err == nil {
			err = e
		}
	}()
	defer func() {
		if rec := recover(); rec != nil {
			p.crash("panic", "run", rec, debug.Stack(), "")
			panic(rec)
		}
	}()
	defer p.watchInterrupt()()
	if p.cfg.Frames > 0 {
		for i := 0; i < p.cfg.Frames; i++ {
			if p.cfg.checkWindow {
				if err := p.checkVisibility(i); err != nil {
					return err
				}
			}
			if !p.Step() {
				if p.cfg.checkWindow && i < 47 && p.Engine.Err() == nil {
					return errors.New("game closed before the window check finished")
				}
				break
			}
		}
		return p.Engine.Err()
	}
	return p.Engine.Run(driver{p: p})
}

func (p *Player) checkVisibility(frame int) error {
	w, ok := p.Engine.Window().(interface {
		Visible() bool
		SetVisible(bool) error
	})
	if !ok {
		return errors.New("window visibility is unavailable")
	}
	switch frame {
	case 8:
		if !w.Visible() {
			return errors.New("the game window did not open")
		}
		return w.SetVisible(false)
	case 16:
		if w.Visible() {
			return errors.New("the game window did not hide")
		}
		p.log.Info("game window hidden")
		return w.SetVisible(true)
	case 32:
		if !w.Visible() {
			return errors.New("the game window did not reappear")
		}
		p.log.Info("game window restored")
	}
	return nil
}

func (p *Player) writeTrace() {
	f, err := os.Create(p.cfg.Trace)
	if err != nil {
		p.log.Error("cannot write the trace", log.F("path", p.cfg.Trace), log.F("err", err.Error()))
		return
	}
	t := p.Engine.Trace()
	if err := trace.WriteChrome(f, t, t.Snapshot(t.Frames())); err != nil {
		p.log.Error("cannot write the trace", log.F("path", p.cfg.Trace), log.F("err", err.Error()))
	}
	f.Close()
}

func (p *Player) Close() {
	if p.closed {
		return
	}
	p.closed = true
	_ = p.finishCapture()
	if p.detach != nil {
		p.detach()
		p.detach = nil
	}
	if p.unrec != nil {
		p.unrec()
		p.unrec = nil
	}
	if p.Scripts != nil {
		p.Scripts.Close()
	}
	if p.Runner != nil {
		p.Runner.Close()
	}
	if p.cfg.Trace != "" && p.Engine != nil {
		p.writeTrace()
	}
	if p.Engine != nil {
		p.Engine.Close()
	}
	if p.Loader != nil {
		p.Loader.Close()
	}
	for i := len(p.closers) - 1; i >= 0; i-- {
		p.closers[i]()
	}
}
