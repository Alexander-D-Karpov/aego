package run

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/diag"
	"go.akarpov.ru/aego/script/harness"
	"go.akarpov.ru/aego/script/workspace"
	"go.akarpov.ru/aego/sdk"
)

type TestDiagnostic struct {
	Code, Severity, Message, File string
	Line, Column                  int
}

type TestSuite struct {
	Diagnostics    []TestDiagnostic `json:",omitempty"`
	Version        int
	Scripts        *harness.Report
	UI             []UITest
	Scenarios      []ScenarioResult `json:",omitempty"`
	Passed, Failed int
	Error          string `json:",omitempty"`
}

type UITest struct {
	File          string
	Seed          uint64 `json:",string"`
	Tick          uint64 `json:",string"`
	Steps, Frames int
	Line          int
	Results       []StepResult `json:",omitempty"`
	Error         string       `json:",omitempty"`
	Details       *UIResult    `json:",omitempty"`
}

// ProfileScenario captures one headless run in a project copy, including unsaved source overlays.
func ProfileScenario(p *project.Project, file string, mods ...sdk.Module) (*TestSuite, *trace.Calls, error) {
	id, err := scenarioFileID(file)
	if err != nil {
		return nil, nil, err
	}
	capture := profileCapture{calls: trace.NewCalls(8192, nil)}
	res, err := playScenario(p, id, 3600, scenarioOptions{capture: &capture}, mods...)
	suite := &TestSuite{Version: 1}
	suite.addScenario(res, err)
	if capture.calls.Revision() == 0 && err != nil {
		return suite, nil, nil
	}
	return suite, capture.calls, nil
}

const uiTestFrames = 3600

func uiFileID(file string) (string, error) {
	name, ok := strings.CutPrefix(file, "tests/ui/")
	id, valid := strings.CutSuffix(name, ".ui.json")
	if !ok || !valid || !filepath.IsLocal(id) || id == "." || len(id) > 160 || strings.ContainsAny(id, "/\\") {
		return "", errors.New("expected a single UI fixture file")
	}
	return id, nil
}

func RunTests(p *project.Project, overlays map[string][]byte, opt harness.Options, diagnostics io.Writer, mods ...sdk.Module) (*TestSuite, error) {
	if strings.HasPrefix(opt.File, "tests/ui/") {
		name, err := uiFileID(opt.File)
		if err != nil || opt.Filter != "" || opt.Case != "" || opt.Variant != "" {
			return nil, errors.New("expected a single UI fixture file")
		}
		suite := &TestSuite{Version: 1}
		suite.runUI(p, name, true, mods...)
		return suite, nil
	}
	if name, ok := strings.CutPrefix(opt.File, "tests/scenarios/"); ok {
		name, ok = strings.CutSuffix(name, ".scenario.json")
		if !ok || !scenarioID.MatchString(name) || opt.Filter != "" || opt.Case != "" || opt.Variant != "" {
			return nil, errors.New("expected a single scenario file")
		}
		suite := &TestSuite{Version: 1}
		suite.addScenario(playScenario(p, name, maxScenarioFrames, scenarioOptions{review: overlays != nil}, mods...))
		return suite, nil
	}
	reg, err := ScriptBindings(p, assembly.Options{Seed: opt.Seed, Testing: true}, mods...)
	if err != nil {
		return nil, err
	}
	ws, err := toolWorkspace(p, reg, true)
	if err != nil {
		return nil, err
	}
	for path, src := range overlays {
		ws.SetOverlay(path, src)
	}
	g, ds := ws.BuildWith(workspace.BuildOptions{IncludeTests: true, TestOverlays: len(overlays) > 0})
	suite := &TestSuite{Version: 1}
	for _, d := range ds {
		issue := TestDiagnostic{Code: d.Code, Severity: d.Severity.String(), Message: d.Message}
		if sp := d.Primary; sp.Valid() {
			issue.File = g.Sources.Path(sp.File)
			issue.Line, issue.Column = g.Sources.LineCol(sp.File, sp.Start)
		}
		suite.Diagnostics = append(suite.Diagnostics, issue)
	}

	if overlays == nil {
		diag.Print(diagnostics, g.Sources, ds)
	}
	if diag.HasErrors(ds) || len(g.Failed) > 0 {
		return suite, errors.New("script test build failed")
	}
	ctx := &bind.Ctx{Log: log.New(log.NewTextSink(diagnostics)).With(toolChannel)}
	scripts, err := harness.Run(g, reg, ctx, opt)
	if err != nil && !errors.Is(err, harness.ErrNoTests) {
		return nil, err
	}
	suite.Scripts = scripts
	if scripts != nil {
		suite.Passed, suite.Failed = scripts.Passed, scripts.Failed
	}
	if opt.File == "" && opt.Case == "" {
		files, err := fixtureFiles(p.Root, "ui")
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		for _, file := range files {
			name, ok := strings.CutSuffix(file.Name(), ".ui.json")
			if ok && strings.Contains(name, opt.Filter) {
				suite.runUI(p, name, false, mods...)
			}
		}
		entries, err := fixtureFiles(p.Root, "scenarios")
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		for _, entry := range entries {
			name, ok := strings.CutSuffix(entry.Name(), ".scenario.json")
			if !ok || !strings.Contains(name, opt.Filter) {
				continue
			}
			suite.runScenario(p, name, false, "", mods...)
		}
	}
	if suite.Passed+suite.Failed == 0 {
		return nil, harness.ErrNoTests
	}
	return suite, nil
}

func (s *TestSuite) runUI(p *project.Project, name string, detailed bool, mods ...sdk.Module) {
	test := UITest{File: name + ".ui.json", Line: 1}
	data, err := readFixture(p, "ui", name, ".ui.json")
	var rep UIResult
	if err == nil {
		rep, err = runUIFixture(p, data, uiTestFrames, func(step StepResult) {
			if step.Failed {
				test.Line = step.Line
			}
			if detailed {
				test.Results = append(test.Results, step)
			}
		}, mods...)
	}
	test.Seed, test.Steps, test.Frames, test.Tick = rep.Seed, rep.Step, rep.Frames, rep.Tick
	if err != nil {
		if rep.Step == 0 {
			test.Line = fixtureErrorLine(data, err)
		}
		test.Error, test.Details = err.Error(), &rep
		s.Failed++
	} else {
		s.Passed++
	}
	s.UI = append(s.UI, test)
}

func (s *TestSuite) runScenario(p *project.Project, name string, render bool, accept string, mods ...sdk.Module) {
	res, err := runScenario(p, name, maxScenarioFrames, render, accept, mods...)
	s.addScenario(res, err)
}

func (s *TestSuite) addScenario(res ScenarioResult, err error) {
	s.Scenarios = append(s.Scenarios, res)
	if err != nil {
		s.Failed++
	} else {
		s.Passed++
	}
}

func toolTest(p *project.Project, args []string, stdout, stderr io.Writer, mods []sdk.Module) int {
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var opt harness.Options
	flags.StringVar(&opt.Filter, "run", "", "test name contains this text")
	flags.StringVar(&opt.File, "file", "", "project-relative *_test.aes, *.ui.json or *.scenario.json path")
	flags.StringVar(&opt.Case, "case", "", "exact package.TestName")
	flags.StringVar(&opt.Variant, "variant", "", "stable variant ID")
	flags.Uint64Var(&opt.VM.Budget, "budget", 10_000_000, "instruction budget per test")
	flags.Uint64Var(&opt.Seed, "seed", 1, "run seed")
	reproducePath := flags.String("reproduce", "", "replay a reviewed scenario ZIP against local tests")
	planOnly := flags.Bool("plan", false, "inspect scenario steps without running the game")
	scenario := flags.String("scenario", "", "exact tests/scenarios/<id>.scenario.json ID")
	accept := flags.String("accept-golden", "", "digest of one reviewed scenario frame")
	var movie movieOption
	flags.Var(&movie, "movie", "first..last, after:mark:frames or failure:frames, append +audio for the mixer")
	render := flags.Bool("render", false, "enable a hidden renderer for a named scenario")
	verbose := flags.Bool("v", false, "list passing tests too")
	machine := flags.Bool("json", false, "write a versioned test report")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintf(stderr, "unexpected argument %q\n", flags.Arg(0))
		return 2
	}
	var suite *TestSuite
	var err error
	specified := false
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "file", "case", "run", "reproduce":
			if strings.TrimSpace(f.Value.String()) == "" {
				err = fmt.Errorf("expected a nonempty --%s selection", f.Name)
			}
		}
		if f.Name == "scenario" {
			specified = true
		}
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if strings.HasPrefix(opt.File, "tests/ui/") || strings.HasPrefix(opt.File, "tests/scenarios/") {
		flags.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "file", "v", "json", "plan":
			default:
				err = fmt.Errorf("test fixture defines its own inputs, remove --%s", f.Name)
			}
		})
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	if *planOnly && opt.File != "" {
		ui := strings.HasPrefix(opt.File, "tests/ui/")
		identify := scenarioFileID
		if ui {
			identify = uiFileID
		}
		id, err := identify(opt.File)
		if err != nil {
			fmt.Fprintln(stderr, "aego: --plan expects a scenario or UI test file")
			return 2
		}
		return printPlan(p, id, ui, *machine, stdout, stderr)
	}
	if *planOnly {
		conflict := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name != "scenario" && f.Name != "plan" && f.Name != "json" {
				conflict = true
			}
		})
		if conflict || !specified || !scenarioID.MatchString(*scenario) {
			fmt.Fprintln(stderr, "aego: --plan requires --scenario and allows only --json")
			return 2
		}
		return printPlan(p, *scenario, false, *machine, stdout, stderr)
	}
	if movie.span != nil && (!specified || !*render) {
		fmt.Fprintln(stderr, "aego: --movie needs --scenario and --render")
		return 2
	}
	if *accept != "" {
		data, err := hex.DecodeString(*accept)
		if !specified || !*render || err != nil || len(data) != 32 {
			fmt.Fprintln(stderr, "aego: --accept-golden needs a review digest, --scenario and --render")
			return 2
		}
	}
	if *reproducePath != "" {
		conflict := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name != "reproduce" && f.Name != "json" && f.Name != "v" {
				conflict = true
			}
		})
		if conflict {
			fmt.Fprintln(stderr, "aego: --reproduce takes its inputs from the report")
			return 2
		}
		suite, err = reproduce(p, *reproducePath, mods)
	} else if specified {
		if !scenarioID.MatchString(*scenario) {
			fmt.Fprintln(stderr, "aego: --scenario requires a valid ID")
			return 2
		}
		conflict := ""
		flags.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "scenario", "render", "movie", "accept-golden", "json", "v":
			default:
				conflict = f.Name
			}
		})
		if conflict != "" {
			fmt.Fprintln(stderr, "aego: scenario defines its own inputs, remove --"+conflict)
			return 2
		}
		suite = &TestSuite{Version: 1}
		suite.addScenario(playScenario(p, *scenario, maxScenarioFrames, scenarioOptions{render: *render, accept: *accept, movie: movie.span}, mods...))
	} else {
		if *render {
			fmt.Fprintln(stderr, "aego: --render requires --scenario")
			return 2
		}
		suite, err = RunTests(p, nil, opt, stderr, mods...)
	}
	if err != nil {
		fmt.Fprintln(stderr, "aego:", err)
		if suite == nil {
			suite = &TestSuite{Version: 1}
		}
		suite.Error = err.Error()
	}
	if *machine {
		if err := json.NewEncoder(stdout).Encode(suite); err != nil {
			fmt.Fprintln(stderr, "aego: writing test report:", err)
			return 1
		}
	} else {
		if suite.Scripts != nil {
			suite.Scripts.Print(stdout, *verbose)
		}
		for _, r := range suite.Scenarios {
			if m := r.Movie; m != nil {
				fmt.Fprintf(stdout, "%s · %s · %d×%d · %d frames at %d fps · %d samples at %d Hz · %d dropped · %s\n", m.Path, m.Codec, m.Width, m.Height, m.Frames, m.FPS, m.Samples, m.Rate, m.Dropped, m.Reason)
			}
			for _, g := range r.Goldens {
				fmt.Fprintf(stdout, "%s · expected %s · diff %s · review %s\n", g.Actual, g.Expected, g.Diff, g.Review)
			}
			if r.Error != "" {
				fmt.Fprintf(stderr, "FAIL %s · %s\n", r.ID, r.Error)
			} else {
				fmt.Fprintf(stdout, "PASS %s · %d steps · %d frames · tick %d\n", r.ID, r.Step, r.Frames, r.Tick)
			}
		}
		for _, test := range suite.UI {
			if test.Error != "" {
				fmt.Fprintf(stderr, "FAIL %s · %s\n", test.File, test.Error)
				_ = json.NewEncoder(stderr).Encode(test.Details)
			} else {
				fmt.Fprintf(stdout, "PASS %s · %d steps · %d frames · tick %d\n", test.File, test.Steps, test.Frames, test.Tick)
			}
		}
	}
	if err != nil || suite.Failed != 0 {
		return 1
	}
	return 0
}

func fixtureFiles(path, kind string) ([]os.DirEntry, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := root.Open(filepath.Join("tests", kind))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	files, err := dir.ReadDir(4097)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(files) > 4096 {
		return nil, fmt.Errorf("too many entries in tests/%s", kind)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name() < files[j].Name() })
	return files, nil
}
