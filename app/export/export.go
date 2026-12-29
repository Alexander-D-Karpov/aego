package export

import (
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/app/bootstrap"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
)

const Owner = "export"

type Options struct {
	Application                  project.BuildApplication
	Context                      context.Context
	Project                      *project.Project
	Engine                       string
	Target                       string
	Profile                      string
	Out                          string
	CC                           string
	CheckOnly                    bool
	StartMuted                   bool
	TrimPrefabs                  bool
	PrefabFolders                string
	PresetID                     string
	Stored, Split, SinglePackage bool
	MaxBytes                     int64
	Compare                      *Report
	Snapshot                     *Snapshot
	Log                          io.Writer
	Progress                     func(float32, string)
}

func (o Options) hasCatalog() bool { return o.Split || o.SinglePackage }

type Target struct {
	OS   string
	Arch string
}

func (t Target) String() string {
	if t.Web() {
		return "web"
	}
	return t.OS + "/" + t.Arch
}

func (t Target) Web() bool {
	return t.OS == "js"
}

func (t Target) Host() bool {
	return t.OS == runtime.GOOS && t.Arch == runtime.GOARCH
}

func (t Target) Exe(name string) string {
	if t.OS == "windows" {
		return name + ".exe"
	}
	return name
}

func Targets() []string {
	return []string{"host", "linux", "windows", "darwin", "web"}
}

func ParseTarget(s string) (Target, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == "host" {
		return Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, nil
	}
	switch s {
	case "web", "js", "wasm", "js/wasm":
		return Target{OS: "js", Arch: "wasm"}, nil
	}
	osName, arch, _ := strings.Cut(s, "/")
	if arch == "" {
		arch = runtime.GOARCH
	}
	switch osName {
	case "macos":
		osName = "darwin"
	case "linux", "windows", "darwin":
	default:
		return Target{}, errs.New(errs.EngineConfig, "unknown export target "+s, log.F("targets", strings.Join(Targets(), ", ")))
	}
	switch arch {
	case "amd64", "arm64":
	default:
		return Target{}, errs.New(errs.EngineConfig, "unsupported architecture "+arch+", use amd64 or arm64")
	}
	return Target{OS: osName, Arch: arch}, nil
}

func ParseProfile(s string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(s))
	switch mode {
	case "", "dev", bundle.Development:
		return bundle.Development, nil
	case bundle.Release, bundle.Debug, project.BuildServer, project.BuildMobile:
		return mode, nil
	}
	return "", errs.New(errs.EngineConfig, "profile must be debug, development, release, server or mobile", log.F("profile", s))
}

func DefaultOut(p *project.Project, t Target, profile string) string {
	if t.Web() {
		return filepath.Join(p.Root, "exports", "web-"+profile)
	}
	return filepath.Join(p.Root, "exports", t.OS+"-"+t.Arch+"-"+profile)
}

func ExeName(p *project.Project) string {
	return project.ModuleName(p.Name)
}

func AppName(p *project.Project) string {
	n := strings.TrimSpace(strings.NewReplacer("/", "-", ":", "-", "\\", "-").Replace(p.Name))
	if n == "" {
		return ExeName(p)
	}
	return n
}

func GameVersion(p *project.Project) string {
	if p.GameVersion != "" {
		return p.GameVersion
	}
	return "0.0.0"
}

type layout struct {
	root string
	bin  string
	data string
	app  string
	exe  string
}

func layoutFor(t Target, out string, p *project.Project) layout {
	if t.Web() {
		return layout{root: out, bin: out, data: filepath.Join(out, bundle.DataDir), exe: WebWasm}
	}
	exe := t.Exe(ExeName(p))
	if t.OS == "darwin" {
		app := filepath.Join(out, AppName(p)+".app")
		return layout{root: out, app: app, exe: exe,
			bin:  filepath.Join(app, "Contents", "MacOS"),
			data: filepath.Join(app, "Contents", "Resources", bundle.DataDir)}
	}
	return layout{root: out, bin: out, data: filepath.Join(out, bundle.DataDir), exe: exe}
}

func (l layout) binary() string {
	return filepath.Join(l.bin, l.exe)
}

type job struct {
	debugScripts map[string][]byte
	resourceKey  string
	selection    prefabSelection
	defaults     *aetext.Node
	opt          Options
	p            *project.Project
	t            Target
	profile      string
	out          string
	l            layout
	native       bool
	snap         *Snapshot
	iconHash     [sha256.Size]byte
	icon         image.Image
	rep          *Report
	start        time.Time
	goroot       string
	files        []webFile
	manifestSize int64
	generation   string
	offline      offlineIdentity
}

func Export(opt Options) (*Report, error) {
	p := opt.Snapshot.ProjectOr(opt.Project)
	if p == nil {
		return nil, errs.New(errs.ProjectNotFound, "export needs a project")
	}
	t, err := ParseTarget(opt.Target)
	if err != nil {
		r := &Report{Version: ReportVersion, Engine: engine.Version, Target: opt.Target, Profile: opt.Profile, Error: err.Error()}
		r.setDiagnostics([]problems.Diagnostic{diag(CodeTarget, problems.Error, err.Error(), project.FileName)})
		return r, err
	}
	profile, err := ParseProfile(opt.Profile)
	if err != nil {
		return nil, err
	}
	if project.CheckOnlyProfile(profile) && !opt.CheckOnly {
		return nil, errs.New(errs.EngineConfig, profile+" supports project checks only. Use --check. No application will be built")
	}
	if opt.MaxBytes < 0 || opt.MaxBytes > 1<<42 {
		return nil, errs.New(errs.EngineConfig, "invalid output size budget")
	}
	if opt.SinglePackage && opt.Split {
		return nil, errs.New(errs.EngineConfig, "choose either one package or separate level packages")
	}
	if (opt.Stored || opt.hasCatalog()) && profile != bundle.Release {
		return nil, errs.New(errs.EngineConfig, "package options require release mode")
	}
	if opt.PresetID != "" {
		b, ok := p.BuildPreset(opt.PresetID)
		if !ok || b.ID != opt.PresetID || b.Application != opt.Application || b.Mode != profile || b.Target != opt.Target || b.MaxBytes != opt.MaxBytes || b.TrimPrefabs != opt.TrimPrefabs || b.PrefabFolders != opt.PrefabFolders || b.StartMuted != opt.StartMuted || b.Stored != opt.Stored || b.Split != opt.Split || b.SinglePackage != opt.SinglePackage {
			return nil, errs.New(errs.EngineConfig, "build preset changed. Reload it before exporting")
		}
	}
	if opt.Application != (project.BuildApplication{}) {
		application, err := opt.Application.ApplyTo(p)
		if err != nil {
			r := &Report{Version: ReportVersion, Engine: engine.Version, Target: t.String(), Profile: profile, Error: err.Error()}
			r.setDiagnostics([]problems.Diagnostic{diag(CodeMeta, problems.Error, err.Error(), project.FileName)})
			return r, err
		}
		p = application
	}
	if opt.StartMuted && !t.Web() {
		return nil, errs.New(errs.EngineConfig, "--start-muted requires a web export")
	}
	out := opt.Out
	if out == "" {
		out = DefaultOut(p, t, profile)
	}
	if out, err = filepath.Abs(out); err != nil {
		return nil, errs.Wrap(err, errs.VFSBadPath, "cannot resolve the output directory")
	}
	j := &job{opt: opt, p: p, t: t, profile: profile, out: out, l: layoutFor(t, out, p),
		native: bootstrap.NeedsNative(p), snap: opt.Snapshot, start: time.Now()}
	j.rep = &Report{AppID: opt.Application.AppID, GameVersion: GameVersion(p), StartScene: p.MainScene.String(), Version: ReportVersion, Engine: engine.Version, Target: t.String(), Profile: profile, PresetID: opt.PresetID, Stored: opt.Stored, Split: opt.Split, SinglePackage: opt.SinglePackage, MaxBytes: opt.MaxBytes, StartMuted: opt.StartMuted, TrimPrefabs: opt.TrimPrefabs, PrefabFolders: opt.PrefabFolders, Out: out, Modules: j.modules()}
	err = j.run()
	j.rep.Millis = time.Since(j.start).Milliseconds()
	if err != nil {
		j.rep.Error = err.Error()
	}
	return j.rep, err
}

func (j *job) run() error {
	j.step(0.02, "checking the project")
	if err := j.ctx().Err(); err != nil {
		return err
	}
	if j.snap == nil {
		snap, done, err := fresh(j.ctx(), j.p, func() { j.step(.04, "importing project assets") })
		if err != nil {
			return err
		}
		defer done()
		j.snap = snap
	}
	ds := append(checkInputs(j.p, j.snap, j.profile, j.native, j), j.snap.verifyProject(j.p)...)
	j.rep.ProjectInputs = j.snap.inputDigest(j.p, j.t.String(), j.profile, j.opt, j.iconHash)
	j.rep.Inputs = j.rep.ProjectInputs
	if project.CheckOnlyProfile(j.profile) {
		ds = append(ds, j.checkResources()...)
		if err := j.ctx().Err(); err != nil {
			return err
		}
	}
	if j.t.Web() {
		ds = append(ds, CheckWeb(j.snap, j.native)...)
	}
	if j.opt.CheckOnly && !project.CheckOnlyProfile(j.profile) {
		if j.opt.MaxBytes > 0 && Blocking(ds) == 0 {
			if err := j.checkDataBudget(); err != nil {
				return err
			}
			if j.rep.DataSize > j.opt.MaxBytes {
				ds = append(ds, diag(CodeBudget, problems.Error, fmt.Sprintf("game data alone uses %d bytes, exceeding the %d byte build budget", j.rep.DataSize, j.opt.MaxBytes), project.FileName))
			}
		}
		if _, err := j.inspectDestination(); err != nil {
			ds = append(ds, diag(CodeMeta, problems.Error, err.Error(), j.out))
		}
	}
	j.rep.setDiagnostics(ds)
	if j.rep.Blocked {
		return errs.New(errs.BuildFailed, fmt.Sprintf("export is blocked by %d problem(s)", Blocking(ds)))
	}
	if j.opt.CheckOnly {
		return nil
	}
	if err := j.toolchain(); err != nil {
		return err
	}
	dest, err := j.stage()
	if err != nil {
		return err
	}
	defer dest.discard(j)
	j.step(0.1, "building the runtime for "+j.t.String())
	if err := j.ctx().Err(); err != nil {
		return err
	}
	if err := j.build(); err != nil {
		if cause := j.ctx().Err(); cause != nil {
			return cause
		}
		return err
	}
	j.step(0.7, "copying the game data")
	if err := j.ctx().Err(); err != nil {
		return err
	}
	if err := j.data(); err != nil {
		return err
	}
	j.step(0.85, "packaging for "+j.t.String())
	if err := j.ctx().Err(); err != nil {
		return err
	}
	if err := j.pack(); err != nil {
		return err
	}
	j.step(0.95, "writing the export manifest")
	if err := j.ctx().Err(); err != nil {
		return err
	}
	if err := j.manifest(); err != nil {
		return err
	}
	j.step(0.98, "verifying game files")
	if err := j.verifyOutput(); err != nil {
		return err
	}
	if err := j.measure(); err != nil {
		return err
	}
	if max := j.opt.MaxBytes; max > 0 && j.rep.Output.Total > max {
		msg := fmt.Sprintf("output uses %d bytes, exceeding the %d byte build budget", j.rep.Output.Total, max)
		j.rep.setDiagnostics(append(j.rep.Diagnostics, diag(CodeBudget, problems.Error, msg, project.FileName)))
		return errs.New(errs.BuildFailed, msg)
	}
	j.step(.99, "checking inputs before publication")
	if err := j.ctx().Err(); err != nil {
		return err
	}
	if ds := j.snap.verifyProject(j.p); len(ds) > 0 {
		j.rep.setDiagnostics(append(j.rep.Diagnostics, ds...))
		return errs.New(errs.BuildFailed, "the project changed during export. Review the inputs and retry")
	}
	current, err := j.runtimeIdentity()
	if err != nil {
		return errs.Wrap(err, errs.BuildFailed, "cannot recheck runtime build inputs")
	}
	if current != j.rep.RuntimeInputs || j.rep.ProjectInputs != j.snap.identity(j.p, j.t.String(), j.profile, j.opt) {
		msg := "runtime or project inputs changed during export. Check the project again"
		j.rep.setDiagnostics(append(j.rep.Diagnostics, diag(CodeImport, problems.Error, msg, project.FileName)))
		return errs.New(errs.BuildFailed, msg)
	}
	if j.opt.Compare != nil {
		diff, err := compare(j.opt.Compare, j.rep)
		if err != nil {
			return err
		}
		j.rep.Comparison = diff
	}
	if err := dest.publish(j); err != nil {
		return err
	}
	j.rep.Published = true
	j.out = ""
	j.step(1, "done")
	return nil
}

func (j *job) step(f float32, msg string) {
	if j.opt.Progress != nil {
		j.opt.Progress(f, msg)
	}
	if j.opt.Log != nil {
		fmt.Fprintf(j.opt.Log, "export: %s\n", msg)
	}
}

func (j *job) modules() []string {
	if j.profile == project.BuildServer {
		return builtin.Headless().IDs()
	}
	out := builtin.Runtime().IDs()
	if j.native {
		out = append(out, "native:"+j.p.Module)
	}
	return out
}

func inside(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func Launchable(p *project.Project, target, out string) (string, error) {
	t, err := ParseTarget(target)
	if err != nil {
		return "", err
	}
	if !t.Web() && !t.Host() {
		return "", errs.New(errs.EngineConfig, "the build is for "+t.String()+"; copy it to that system to run it")
	}
	l := layoutFor(t, out, p)
	switch {
	case t.Web():
		return l.root, nil
	case t.OS == "darwin":
		return l.app, nil
	}
	return l.binary(), nil
}
