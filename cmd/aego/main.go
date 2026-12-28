package main

import (
	"flag"
	"fmt"
	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/app/agent/mcp"
	"go.akarpov.ru/aego/engine/i18n"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/app/bootstrap"
	"go.akarpov.ru/aego/app/docstool"
	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/app/updates"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/script/diag"
)

func main() {
	setLanguage()
	confirm, code, done := updates.Guard(os.Args)
	if done {
		os.Exit(code)
	}
	code = dispatch(os.Args[1:])
	confirm()
	os.Exit(code)
}

// setLanguage picks the CLI language: AEGO_LANG, else the locale of the environment (D348).
func setLanguage() {
	pref := os.Getenv("AEGO_LANG")
	var locales []string
	for _, v := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if l := os.Getenv(v); l != "" && l != "C" && l != "POSIX" {
			locales = append(locales, l)
			break
		}
	}
	b := i18n.Default()
	b.SetLanguage(i18n.Resolve(pref, locales, b.Languages()))
}

func dispatch(args []string) int {
	if len(args) >= 2 && args[0] == "project" && args[1] == "upgrade" {
		return cmdUpgrade(args[2:])
	}
	if len(args) == 0 {
		usage()
		return 2
	}
	switch args[0] {
	case "crash":
		return cmdCrash(args[1:])
	case "debug", "profile":
		if args[0] == "profile" {
			if len(args) < 2 || args[1] != "script" {
				fmt.Fprintln(os.Stderr, "usage: aego profile script [dir] [--frames n] [--trace]")
				return 2
			}
			args = append([]string{"profile"}, args[2:]...)
		}
		dir, rest := firstArg(args[1:])
		p, err := openProject(dir)
		if err != nil {
			return fail(err)
		}
		if args[0] == "profile" {
			rest = slices.Clone(rest)
			for i := 0; i < len(rest); i++ {
				key, value, inline := strings.Cut(rest[i], "=")
				if key != "-compare" && key != "--compare" {
					continue
				}
				if !inline {
					i++
					if i == len(rest) {
						break
					}
					value = rest[i]
				}
				if value != "" {
					full, err := filepath.Abs(value)
					if err != nil {
						return fail(err)
					}
					if inline {
						rest[i] = key + "=" + full
					} else {
						rest[i] = full
					}
				}
			}
		}
		return scriptTool(p, append([]string{args[0]}, rest...)...)
	case "new":
		return cmdNew(args[1:])
	case "run":
		return cmdRun(args[1:])
	case "edit":
		return cmdEdit(args[1:])
	case "build":
		return cmdBuild(args[1:])
	case "content":
		return cmdContent(args[1:])
	case "pak":
		if len(args) >= 2 && args[1] == "report" {
			dir, extra := firstArg(args[2:])
			if len(extra) > 0 {
				usage()
				return 2
			}
			p, err := openProject(dir)
			if err != nil {
				return fail(err)
			}
			return scriptTool(p, "pak", "report")
		}
		return run.Tool(nil, args, os.Stdout, os.Stderr)
	case "export":
		return cmdExport(args[1:])
	case "bootstrap":
		return cmdBootstrap(args[1:])
	case "import":
		return cmdImport(args[1:])
	case "source-recovery":
		return cmdSourceRecovery(args[1:])
	case "check":
		return cmdCheck(args[1:])
	case "icons":
		return cmdIcons(args[1:])
	case "examples":
		return cmdRemoteExamples(args[1:])
	case "mcp":
		return cmdMcp(args[1:])
	case "docs":
		return cmdDocs(args[1:])
	case "test":
		return cmdTest(args[1:])
	case "dump":
		return cmdDump(args[1:])
	case "--tool":
		p, err := openProject(".")
		if err != nil {
			return fail(err)
		}
		return scriptTool(p, args[1:]...)
	case "update":
		return cmdUpdate(args[1:])
	case "release":
		return cmdRelease(args[1:])
	case "version", "--version":
		return cmdVersion()
	case "help", "-h", "--help":
		usage()
		return 0
	}
	if slices.Contains(agent.Groups(), args[0]) {
		return cmdAgent(args)
	}
	fmt.Fprintln(os.Stderr, i18n.Tr("cli.unknown_command", "unknown command {name}", i18n.Str("name", strconv.Quote(args[0]))))
	usage()
	return 2
}

func usage() {
	fmt.Fprint(os.Stderr, i18n.Tr("cli.usage", `aego <command> [flags]

  new <dir> [--template empty|2d|2.5d|3d] [--module m] [--example name] [--native]
                         create a project from a template or an engine example
  run [dir]              import assets and run the game
  edit [dir|file] [--launcher recent|new]
                         open a project, or one of its scenes, in the editor; without a project opens the launcher
  build [dir]            build the native binary
  export [dir] [--target host|linux|windows|darwin] [--debug|--release|--development] [--out dir] [--check] [--json]
                         build a distributable game that runs without Go and project sources
  bootstrap [dir]        regenerate .aego/generated for the native module without building
  import [dir] [--force] reimport all assets
  check [dir] [--manifest file] [--explain] [--ensure-meta]  parse every document, audit .meta files and type-check scripts
  icons [check|list] [dir] [--json] [--out file]  check icon use against the icon sources, or print the manifest
  test [dir] [--reproduce report.zip] [--scenario id [--plan | --render [--movie first..last[+audio]] [--accept-golden digest]]] [-run name] [--file path] [--case pkg.Test] [--variant id] [-v] [--json] [--determinism [--frames n] [--every n] [--seed s] [--scene file] [--strict] [--json]]
                         run scripts, UI tests or scenarios, inspect a JSON test with --file path --plan, or compare two game runs
  dump script <pkg|Type> [--func name]  disassemble a script package with source lines
  docs export|check|build|serve  documentation registry, site and playground
  mcp [--project dir] [--watch]   serve the project to an AI agent over MCP (stdio)
  update [status|check|apply|restore] [--channel stable|nightly]   check for and install a new Aego, or go back to the previous one
  release keygen|manifest ...     make a signing key and the signed release.json of a release
  scene|prefab|data|refs|asset|schema|project|ui|locale <verb> ...   edit project files without the editor, see aego scene help
  version                print the engine version and the commit it was built from
`))
	fmt.Fprintln(os.Stderr, i18n.Tr("cli.content.usage", "  content --help         inspect, compare and stage game content"))
	fmt.Fprintln(os.Stderr, i18n.Tr("cli.crash.usage", "  crash --help           inspect and manage local crash reports"))
	fmt.Fprintln(os.Stderr, i18n.Tr("cli.debug.usage", "  debug [dir]             local script debugger on stdin and stdout"))
	fmt.Fprintln(os.Stderr, i18n.Tr("cli.profile.usage", "  profile script [dir]    record script and host calls"))
	fmt.Fprintln(os.Stderr, i18n.Tr("cli.upgrade.usage", "  project upgrade --help  review, back up or migrate project settings"))
	fmt.Fprintln(os.Stderr, i18n.Tr("cli.pak.usage", "  pak list|info|verify|extract <archive>  inspect game archives; pak report [dir] lists project dependencies"))
	fmt.Fprintln(os.Stderr, i18n.Tr("cli.examples.usage", "  examples <clone|open|recent|reopen|check|link|inspect>  manage remote example copies"))
	fmt.Fprintln(os.Stderr, i18n.Tr("cli.source_recovery.usage_line", "  source-recovery <status|restore>  inspect or explicitly recover interrupted source edits"))
}

func openProject(dir string) (*project.Project, error) {
	if dir == "" {
		dir = "."
	}
	root, err := project.Find(dir)
	if err != nil {
		return nil, err
	}
	return project.Load(root)
}

func projectFlag(args []string) string {
	for i, a := range args {
		switch {
		case a == "--project" && i+1 < len(args):
			return args[i+1]
		case strings.HasPrefix(a, "--project="):
			return strings.TrimPrefix(a, "--project=")
		}
	}
	return ""
}

func cmdAgent(args []string) int {
	if len(args) > 1 && args[1] == "help" {
		agent.Usage(os.Stdout)
		return 0
	}
	p, err := openProject(projectFlag(args))
	if err != nil {
		return fail(err)
	}
	if _, _, ok := agent.EditorProxy(p.Root); !ok && bootstrap.NeedsNative(p) {
		return scriptTool(p, append([]string{"agent"}, args...)...)
	}
	return agent.Main(p, args, os.Stdout, os.Stderr, agent.Options{Run: run.AgentRunner()})
}

func cmdMcp(args []string) int {
	p, err := openProject(projectFlag(args))
	if err != nil {
		return fail(err)
	}
	if _, _, ok := agent.EditorProxy(p.Root); !ok && bootstrap.NeedsNative(p) {
		return scriptTool(p, append([]string{"mcp"}, args...)...)
	}
	return mcp.Main(p, args, os.Stdin, os.Stdout, os.Stderr, agent.Options{Run: run.AgentRunner()})
}

func firstArg(args []string) (string, []string) {
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		return args[0], args[1:]
	}
	return "", args
}

func cmdNew(args []string) int {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	tmpl := fs.String("template", projects.Template2D, i18n.Tr("cli.new.flag.template", "empty, 2d, 2.5d or 3d"))
	module := fs.String("module", "", i18n.Tr("cli.new.flag.module", "module path, defaults to the directory name"))
	example := fs.String("example", "", i18n.Tr("cli.new.flag.example", "copy an engine example instead of a template"))
	native := fs.Bool("native", false, i18n.Tr("cli.new.flag.native", "create a project with a native Go module"))
	engineDir := fs.String("engine", "", i18n.Tr("cli.new.flag.engine", "path to the aego source tree for native projects and examples"))
	dir, rest := firstArg(args)
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	if dir == "" {
		fmt.Fprintln(os.Stderr, i18n.Tr("cli.new.usage", "usage: aego new <dir> [--template empty|2d|2.5d|3d] [--module m] [--example name] [--native] [--engine dir]"))
		return 2
	}
	opt := projects.Options{Dir: dir, Template: *tmpl, Module: *module, Example: *example, Native: *native}
	if *native || *example != "" {
		root, err := projects.EngineRoot(*engineDir)
		if err != nil {
			return fail(err)
		}
		opt.Engine = root
	}
	p, err := projects.Create(opt)
	if err != nil {
		return fail(err)
	}
	if err := projects.Verify(p, os.Stderr); err != nil {
		return fail(err)
	}
	what := "template " + *tmpl
	if *example != "" {
		what = "example " + *example
	}
	fmt.Printf("Created %s (%s). Run: aego edit %s\n", dir, what, dir)
	return 0
}

func cmdBootstrap(args []string) int {
	dir, _ := firstArg(args)
	p, err := openProject(dir)
	if err != nil {
		return fail(err)
	}
	if !p.Native {
		fmt.Fprintln(os.Stderr, i18n.Tr("cli.bootstrap.not_native", "project has native=false, nothing to bootstrap"))
		return 1
	}
	for _, m := range []bootstrap.Mode{bootstrap.ModeRun, bootstrap.ModeManifest} {
		path, err := bootstrap.Generate(p, m)
		if err != nil {
			return fail(err)
		}
		fmt.Println(path)
	}
	return 0
}

func cmdRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	headless := fs.Bool("headless", false, i18n.Tr("cli.run.flag.headless", "run without a window"))
	frames := fs.Int("frames", 0, i18n.Tr("cli.run.flag.frames", "run a fixed number of frames"))
	debug := fs.Bool("debug", false, i18n.Tr("cli.run.flag.debug", "verbose logging and gpu debug output"))
	scenePath := fs.String("scene", "", i18n.Tr("cli.run.flag.scene", "load this scene file instead of the main scene"))
	tracePath := fs.String("trace", "", i18n.Tr("cli.run.flag.trace", "write a Chrome trace of the last 239 frames to this file on exit"))
	settingsProfile := fs.String("profile", "", i18n.Tr("cli.run.flag.profile", "player settings profile, default when empty"))
	dir, rest := firstArg(args)
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	p, err := openProject(dir)
	if err != nil {
		return fail(err)
	}
	if bootstrap.NeedsNative(p) {
		if *tracePath != "" {
			rest = absTraceArg(rest, *tracePath)
		}
		if *headless || *frames > 0 {
			binary, err := bootstrap.Build(p, bootstrap.HostTarget(), bootstrap.ModeRun, engine.Version, nil)
			if err != nil {
				return fail(err)
			}
			cmd := exec.Command(binary, rest...)
			cmd.Dir = p.Root
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			return exitCode(cmd.Run())
		}
		return superviseNative(p, rest)
	}
	cfg := run.Config{
		Headless:  *headless,
		Frames:    *frames,
		Debug:     *debug,
		Watch:     *frames == 0,
		ScenePath: *scenePath,
		Trace:     *tracePath,
		Profile:   *settingsProfile,
	}
	if err := run.Run(p, cfg); err != nil {
		return fail(err)
	}
	return 0
}

func absTraceArg(args []string, path string) []string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return args
	}
	out := append([]string(nil), args...)
	for i, a := range out {
		switch {
		case (a == "-trace" || a == "--trace") && i+1 < len(out):
			out[i+1] = abs
		case strings.HasPrefix(a, "-trace=") || strings.HasPrefix(a, "--trace="):
			out[i] = "--trace=" + abs
		}
	}
	return out
}

func cmdEdit(args []string) int {
	// A protocol handler accepts exactly one untrusted URL, never general editor flags or a project path supplied by the URL launcher.
	if len(args) > 0 && args[0] == "--example-link" {
		if err := edit.StartCLIExampleLink(args[1:]); err != nil {
			return fail(err)
		}
		return 0
	}
	// Treat AppImage %u file URIs as a single local project argument. Reject remote hosts and editor flags.
	if len(args) > 0 && args[0] == "--file-link" {
		file, err := desktopFileArg(args[1:])
		if err != nil {
			return fail(err)
		}
		if err := edit.Start(edit.Entry{Arg: file, Verb: "edit"}); err != nil {
			return fail(err)
		}
		return 0
	}
	fs := flag.NewFlagSet("edit", flag.ContinueOnError)
	debug := fs.Bool("debug", false, i18n.Tr("cli.edit.flag.debug", "verbose logging and gpu debug output"))
	hidden := fs.Bool("hidden", false, i18n.Tr("cli.edit.flag.hidden", "create the window without showing it"))
	headless := fs.Bool("headless", false, i18n.Tr("cli.edit.flag.headless", "run without a window"))
	frames := fs.Int("frames", 0, i18n.Tr("cli.edit.flag.frames", "run a fixed number of frames and exit"))
	cpu := fs.String("cpuprofile", "", i18n.Tr("cli.edit.flag.cpuprofile", "write a cpu profile to this file"))
	settingsProfile := fs.String("profile", "", i18n.Tr("cli.edit.flag.profile", "player settings profile, default when empty"))
	tab := fs.String("launcher", "", i18n.Tr("cli.edit.flag.launcher", "open the launcher on its recent or new tab"))
	dir, rest := firstArg(args)
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	profile := *cpu
	if profile != "" {
		if abs, err := filepath.Abs(profile); err == nil {
			profile = abs
		}
	}
	err := edit.Start(edit.Entry{
		Config: edit.Config{Debug: *debug, Hidden: *hidden, Headless: *headless, Frames: *frames, CPUProfile: profile, Profile: *settingsProfile},
		Arg:    dir, Launcher: *tab, Verb: "edit",
	})
	if err != nil {
		return fail(err)
	}
	return 0
}

func cmdBuild(args []string) int {
	dir, _ := firstArg(args)
	p, err := openProject(dir)
	if err != nil {
		return fail(err)
	}
	if !p.Native {
		fmt.Fprintln(os.Stderr, i18n.Tr("cli.build.not_native", "project has native=false, nothing to build"))
		return 1
	}
	binary, err := bootstrap.Build(p, bootstrap.HostTarget(), bootstrap.ModeRun, engine.Version, nil)
	if err != nil {
		return fail(err)
	}
	fmt.Println(binary)
	return 0
}

func cmdImport(args []string) int {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	force := fs.Bool("force", false, i18n.Tr("cli.import.flag.force", "ignore the artifact cache"))
	dir, rest := firstArg(args)
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	if dir == "" && fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	p, err := openProject(dir)
	if err != nil {
		return fail(err)
	}
	if *force {
		os.RemoveAll(filepath.Join(p.CacheDir(), "artifacts"))
		os.Remove(filepath.Join(p.CacheDir(), "index.aetext"))
	}
	ws, err := projects.OpenWorkspace(p, "", false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aego:", err)
		return 2
	}
	imps, err := run.Importers(ws)
	if err != nil {
		return fail(err)
	}
	pl, err := pipeline.Open(p, imps, log.New(log.NewTextSink(os.Stderr)))
	if err != nil {
		return fail(err)
	}
	defer pl.Close()
	added, removed, err := pl.Scan()
	if err != nil {
		return fail(err)
	}
	batch, err := pl.ImportAll()
	if err != nil {
		return fail(err)
	}
	fmt.Printf("scanned: %d new, %d missing\nimported: %d, failed: %d\n",
		len(added), len(removed), len(batch.Imported), len(batch.Failed))
	if len(batch.Retry) > 0 {
		fmt.Fprintf(os.Stderr, "asset inputs changed during import (%d pending), run the import again\n", len(batch.Retry))
	}
	if len(batch.Failed)+len(batch.Retry) > 0 {
		for id, e := range batch.Failed {
			fmt.Fprintf(os.Stderr, "  %s: %v\n", id, e)
		}
		return 1
	}
	return 0
}

func cmdCheck(args []string) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	manifestPath := fs.String("manifest", "", i18n.Tr("cli.check.flag.manifest", "check against this bindings manifest instead of building one"))
	explain := fs.Bool("explain", false, i18n.Tr("cli.check.flag.explain", "print the reference entry of every reported diagnostic code"))
	ensure := fs.Bool("ensure-meta", false, i18n.Tr("cli.check.flag.ensure_meta", "write missing .meta files instead of reporting them"))
	dir, rest := firstArg(args)
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	p, err := openProject(dir)
	if err != nil {
		return fail(err)
	}
	problems := projects.CheckDocuments(p, os.Stderr)
	problems += projects.CheckSections(p, os.Stderr)
	ws, err := projects.OpenWorkspace(p, *manifestPath, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aego:", err)
		return 2
	}
	imps, err := run.Importers(ws)
	if err != nil {
		return fail(err)
	}
	mode := pipeline.MetaReadOnly
	if *ensure {
		mode = pipeline.MetaEnsure
	}
	issues, err := pipeline.Audit(p, imps, mode)
	if err != nil {
		return fail(err)
	}
	var explanations []diag.Diagnostic
	addCode := func(code string) {
		if *explain {
			explanations = append(explanations, diag.Diagnostic{Code: code})
		}
	}
	for _, is := range issues {
		addCode(is.Code())
		fmt.Fprintf(os.Stderr, "%s: %s %s\n", is.Path, is.Code(), is.Message())
		problems++
	}
	problems += projects.CheckAssetsWithCodes(p, imps, mode, os.Stderr, addCode)
	snap := ws.Snapshot()
	diag.Print(os.Stderr, snap.Sources, snap.Diagnostics)
	if *explain && len(explanations)+len(snap.Diagnostics) > 0 {
		if reg, err := docstool.Registry(nil, nil); err != nil {
			fmt.Fprintln(os.Stderr, "aego: explain:", err)
		} else {
			docstool.Explain(os.Stderr, reg, append(explanations, snap.Diagnostics...))
		}
	}
	if n := snap.Errors(); n > 0 {
		fmt.Fprintln(os.Stderr, i18n.TrN("cli.check.script_errors", int64(n), "scripts: {n} error", "scripts: {n} errors"))
		problems++
	}
	if problems > 0 {
		fmt.Fprintln(os.Stderr, i18n.TrN("cli.check.problems", int64(problems), "check: {n} problem", "check: {n} problems"))
		return 1
	}
	fmt.Println("check: ok")
	return 0
}

func fail(err error) int {
	fmt.Fprintln(os.Stderr, "aego:", err)
	return 1
}
