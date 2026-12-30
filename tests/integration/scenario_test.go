package integration

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/app/agent/mcp"
	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/editor/panels/docs"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/editor/panels/watch"
	"go.akarpov.ru/aego/editor/shell"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/scenario"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/sdk"
)

func TestScenarioPlanMatchesExecution(t *testing.T) {
	p, err := project.Load(copyExample(t, "scriptreload"))
	if err != nil {
		t.Fatal(err)
	}
	const file = "tests/scenarios/single-reward.scenario.json"
	data, err := os.ReadFile(filepath.Join(p.Root, file))
	if err != nil {
		t.Fatal(err)
	}
	live := run.InspectScenario(p.Module, file, data)
	var buf, stderr bytes.Buffer
	var saved scenario.Plan
	code := run.Tool(p, []string{"test", "--scenario", "single-reward", "--plan", "--json"}, &buf, &stderr)
	if code != 0 || json.Unmarshal(buf.Bytes(), &saved) != nil || !reflect.DeepEqual(live, saved) || len(saved.Steps) != 12 || saved.Seed != "73" || saved.NeedsRender {
		t.Fatal(code, buf.String(), stderr.String())
	}
	actual, err := run.RunScenario(p, "single-reward", 120, false)
	if err != nil || len(actual.Steps) != len(saved.Steps) {
		t.Fatal(err, actual)
	}
	for i, step := range actual.Steps {
		want := saved.Steps[i]
		if want.Target != step.Target || want.Value != step.Value || want.Kind != step.Kind || want.Phase != step.Phase || want.Line != step.Line || want.Tick != step.TargetTick || want.Frame != step.TargetFrame {
			t.Fatalf("step %d: plan %+v, executed %+v", i+1, want, step)
		}
	}
	if actual.Steps[1].Tick != 11 || actual.Steps[1].TargetTick != 12 || actual.Steps[2].Tick != 12 || actual.Steps[5].Frame != 15 || actual.Steps[5].Tick != 14 || actual.Steps[6].Frame != 18 || actual.Steps[6].Tick != 14 {
		t.Fatalf("incorrect clock at input or pause boundary: %+v", actual.Steps)
	}
	draft := bytes.Replace(data, []byte(`"equals": "12"`), []byte(`"equals": "777"`), 1)
	preview := run.InspectScenario(p.Module, file, draft)
	if preview.Steps[2].Value != "777" || preview.Steps[2].Line != 13 || live.Steps[2].Value != "12" {
		t.Fatal(preview)
	}
	invalid := bytes.Replace(data, []byte(`"before"`), []byte(`"later"`), 1)
	if result := run.InspectScenario(p.Module, file, invalid); result.Error == "" || result.Line != 12 || len(result.Steps) > 0 {
		t.Fatal(result)
	}
	for _, args := range [][]string{{"--plan"}, {"--plan", "--scenario", "single-reward", "--render"}, {"--plan", "--scenario", "unknown"}, {"--plan", "--scenario", "../escape"}} {
		if run.Tool(p, append([]string{"test"}, args...), &buf, &stderr) == 0 {
			t.Fatal("accepted", args)
		}
	}
}

func TestRewardScenario(t *testing.T) {
	p, err := project.Load(copyExample(t, "scriptreload"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := run.RunScenario(p, "single-reward", 120, false)
	if err != nil {
		t.Fatal(err)
	}
	verifySingleReward(t, r)
	t.Log("headless reward reached 12 coins and one grant at tick 60")
}

func verifySingleReward(t *testing.T, r run.ScenarioResult) {
	t.Helper()
	if len(r.Steps) != 12 || r.Steps[2].Line != 13 || r.Steps[2].Tick != 12 || r.Steps[2].Actual != "12" || r.Steps[2].Failed || r.Steps[11].Frame != 63 {
		t.Fatalf("scenario steps: %+v", r.Steps)
	}
	if r.Tick != 60 || r.Frames != 63 || r.Step != 12 || len(r.Marks) != 1 || r.Marks[0].Tick != 12 || r.Actual != "1" ||
		r.Steps[0].Actual != "7" || r.Steps[10].Actual != "12" || r.Steps[11].Actual != "1" {
		t.Fatalf("%+v", r)
	}
}

func TestCodeSingleReward(t *testing.T) {
	_, _, execute, verify := setupCodeScenario(t)
	execute(scripteditor.CommandTestFile)
	verify()
	t.Log("Code passed all assertions in the original single-reward scenario")
}

func TestScenarioCommands(t *testing.T) {
	p, err := project.Load(copyExample(t, "scriptreload"))
	if err != nil {
		t.Fatal(err)
	}
	var buf, stderr bytes.Buffer
	var want string
	for _, args := range [][]string{{"test", "--json", "--scenario", "single-reward"}, {"test", "--json"}} {
		buf.Reset()
		var result run.TestSuite
		code := run.Tool(p, args, &buf, &stderr)
		if json.Unmarshal(buf.Bytes(), &result) != nil || code != 0 || result.Passed != 1 || len(result.Scenarios) != 1 || result.Scenarios[0].Tick != 60 {
			t.Fatal(code, buf.String(), stderr.String())
		}
		verifySingleReward(t, result.Scenarios[0])
		if want != "" && want != result.Scenarios[0].Hash {
			t.Fatal("different scenario state", want, result.Scenarios[0].Hash)
		}
		want = result.Scenarios[0].Hash
	}
	t.Log("CLI single and suite runs agreed on 12 coins, one grant and the final hash")
	kit, err := agent.NewKit(p, agent.Options{Run: run.AgentRunner()})
	if err != nil {
		t.Fatal(err)
	}
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"scenario","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"scene_run","arguments":{"scenario":"single-reward","frames":120}}}
`)
	buf.Reset()
	if err := mcp.Serve(in, &buf, mcp.Options{Kit: kit}); err != nil || !strings.Contains(buf.String(), want) || !strings.Contains(buf.String(), "granted") {
		t.Fatal(err, buf.String())
	}
	if code := run.Tool(p, []string{"test", "--scenario", ""}, &buf, &stderr); code != 2 {
		t.Fatal("empty --scenario was accepted")
	}
	if _, err := agent.RunRequestOf(agent.Args{"scenario": ""}, 120, 73); err == nil {
		t.Fatal("empty fixture was accepted")
	}
	if _, err := agent.RunRequestOf(agent.Args{"scenario": "single-reward", "file": "other"}, 120, 73); err == nil {
		t.Fatal("ambiguous request")
	}
}

func TestScenarioRejectsInvalidPlans(t *testing.T) {
	p, err := project.Load(copyExample(t, "scriptreload"))
	if err != nil {
		t.Fatal(err)
	}
	const name = "single-reward"
	path := filepath.Join(p.Root, "tests/scenarios", name+".scenario.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		before, after, reason string
		frames                int
	}{
		{`"version": 1`, `"version": 2`, "v1", 0},
		{`"horizontal"`, `"missing"`, "unknown action", 0},
		{`"input"`, `"MissingMod"`, "missing module", 0},
		{`"seed": "73"`, `"seed": 73`, "unmarshal", 0},
		{`"equals": "12"`, `"equals": "13"`, "observed 12", 12},
		{`"frame": 18`, `"frame": 13`, "backwards", 0},
		{`"frame": 18`, `"frame": 99`, "frame", 0},
		{`"pause": false`, `"pause": true`, "paused true", 90},
		{`"tick": 12, "phase": "after", "mark": "granted"`, `"frame": 12, "phase": "after", "capture": "granted"`, "requires rendering", 0},
	} {
		if err := os.WriteFile(path, bytes.Replace(raw, []byte(tc.before), []byte(tc.after), 1), 0600); err != nil {
			t.Fatal(err)
		}
		result, err := run.RunScenario(p, name, 120, false)
		if err == nil || !strings.Contains(result.Error, tc.reason) || result.Frames != tc.frames {
			t.Fatalf("%+v gave %+v", tc, result)
		}
	}
}

func setupCodeScenario(t *testing.T) (*edit.Session, func(string, string, string), func(string), func()) {
	t.Helper()
	return setupCodeFixture(t, "scriptreload", "scripts/demo/reward.aes", "tests/scenarios/single-reward.scenario.json")
}

func setupCodeFixture(t *testing.T, example, script, file string, mods ...sdk.Module) (*edit.Session, func(string, string, string), func(string), func()) {
	t.Helper()
	p, err := project.Load(copyExample(t, example))
	if err != nil {
		t.Fatal(err)
	}
	return openCodeFixture(t, p, script, file, mods...)
}

func openCodeFixture(t *testing.T, p *project.Project, script, file string, mods ...sdk.Module) (*edit.Session, func(string, string, string), func(string), func()) {
	t.Helper()
	s, err := edit.Open(p, edit.Config{Headless: true, NoWatch: true, Logger: log.Nop()}, mods...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	s.Step()
	ctx := s.App.Context()
	if d, ok := ctx.Commands.Get(scripteditor.CommandAutosave); ok && d.Checked() {
		if err := ctx.Commands.Run(scripteditor.CommandAutosave); err != nil {
			t.Fatal(err)
		}
	}
	original := map[string][]byte{}
	for _, path := range []string{script, file} {
		if _, ok := original[path]; ok {
			continue
		}
		ctx.Open(context.At(path, 1, 1))
		s.Step()
		d := ctx.Docs.Script(path)
		if d == nil {
			t.Fatal("missing code tab", path)
		}
		original[path] = bytes.Clone(d.Code.Bytes())
	}
	replace := func(file, from, to string) {
		doc := ctx.Docs.Script(file)
		i := bytes.Index(doc.Code.Bytes(), []byte(from))
		if i < 0 {
			t.Fatal(file, from)
		}
		doc.Code.Replace(i, len(from), to)
	}
	run := func(cmd string) {
		t.Helper()
		if !ctx.Commands.Enabled(cmd) {
			t.Fatal("command unavailable", cmd)
		}
		if err := ctx.Commands.Run(cmd); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(20 * time.Second)
		for !ctx.Commands.Enabled(shell.CommandRunTests) {
			if time.Now().After(deadline) {
				t.Fatal("test task did not finish")
			}
			s.Step()
			time.Sleep(time.Millisecond)
		}
	}
	return s, replace, run, func() {
		t.Helper()
		passed := false
		for _, entry := range s.App.ConsoleMessages() {
			if strings.Contains(entry.Text, "PASS "+strings.TrimSuffix(filepath.Base(file), ".scenario.json")) && entry.Path == file {
				passed = true
			}
		}
		if !passed {
			t.Fatal(s.App.ConsoleMessages())
		}
		for path, want := range original {
			if data, err := os.ReadFile(filepath.Join(p.Root, path)); err != nil || !bytes.Equal(data, want) {
				t.Fatal("changed authoring files", path, err)
			}
		}
	}
}

func TestCodeRunsScenario(t *testing.T) {
	const file = "tests/scenarios/single-reward.scenario.json"
	const script = "scripts/demo/reward.aes"
	s, replace, run, verify := setupCodeScenario(t)
	ctx := s.App.Context()
	replace(script, "Coins += 5", "Coins += 6")
	replace(file, `"equals": "12"`, `"equals": "14"`)
	run(scripteditor.CommandScenarioPlan)
	run(scripteditor.CommandTestFile)
	issues, _ := ctx.ScriptProblems(nil)
	linked := false
	for _, d := range issues {
		if d.Category == "tests" && d.Path == file && d.Line == 13 && strings.Contains(d.Message, "expected 14, observed 13") {
			ctx.Open(context.At(d.Path, d.Line, 1))
			s.Step()
			doc := ctx.Docs.Script(file)
			linked = doc.Code.Cursor() == doc.Code.LineStart(12)
			break
		}
	}
	if !linked {
		t.Fatalf("failure with wrong source link: %+v %+v", issues, s.App.ConsoleMessages())
	}
	replace(file, `"equals": "14"`, `"equals": "13"`)
	replace(file, `"equals": "12"`, `"equals": "13"`)
	run(scripteditor.CommandProfileScenario)
	s.Step()
	if !s.App.Workspace().Visible(workspace.Profiler) {
		t.Fatal("scenario recording did not open the profiler", s.App.ConsoleMessages())
	}
	capture := s.App.Profiler().ScenarioCalls()
	if capture == nil {
		t.Fatal("missing scenario profile")
	}
	match := false
	hash := sha256.Sum256(ctx.Docs.Script(script).Code.Bytes())
	capture.Each(func(c trace.Call) {
		if c.File == script && c.SourceHash == hash && c.Name == "Reward.FixedUpdate" && c.Tick == 12 {
			match = true
		}
	})
	if !match {
		t.Fatal("recorded calls did not match the edited script and tick")
	}
	replace(script, "Coins += 6", "Coins += 7")
	s.Step()
	if s.App.Profiler().ScenarioCalls() != nil {
		t.Fatal("showed timings for stale revision")
	}
	replace(script, "Coins += 7", "Coins += 6")
	run(shell.CommandRunTests)
	verify()
}

type airlockScenario struct {
	scenario, statement, local, inputHash string
	coins, step                           int
}

func TestSignalRewardScenarioInCode(t *testing.T) {
	checkRewardScenario(t, airlockScenario{
		scenario: "radio-reward", statement: `save.SetGlobalInt("arrivals", receipt + 1)`,
		local: "receipt", inputHash: "10d79001", coins: 12, step: 4,
	})
}

func TestSignalSealedScenarioInCode(t *testing.T) {
	checkRewardScenario(t, airlockScenario{
		scenario: "radio-sealed", statement: `sequence.Choose(film, sequence.Token(film), "seal")`,
		local: "token", inputHash: "0ea9a111", coins: 7, step: 3,
	})
}

func checkRewardScenario(t *testing.T, route airlockScenario) {
	t.Helper()
	file := "tests/scenarios/" + route.scenario + ".scenario.json"
	const script = "scripts/radio/receiver.aes"
	before := route.statement
	after := before + "\n                " + `save.SetGlobalInt("coins", save.GlobalInt("coins", 7) + 5)`
	failure := fmt.Sprintf("expected %d, observed %d", route.coins, route.coins+5)
	s, replace, execute, verify := setupCodeFixture(t, "last-signal", script, file)
	ctx := s.App.Context()
	raw := ctx.Docs.Script(file).Code.Bytes()
	at := bytes.Index(raw, []byte(`"global": "coins"`))
	if at < 0 {
		t.Fatal("missing balance assertion")
	}
	line := 1 + bytes.Count(raw[:at], []byte("\n"))
	if archive := os.Getenv("AEGO_TEST_SCENARIO_ZIP"); archive != "" {
		data, err := os.ReadFile(archive)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(s.Project.Root, ".aego", "diagnostics")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(archive)), data, 0600); err != nil {
			t.Fatal(err)
		}
		replace(script, before, after)
		debugSavedReward(t, s, file, script, route)
		issues, _ := ctx.ScriptProblems(nil)
		red := false
		for _, v := range issues {
			red = red || v.Path == file && strings.Contains(v.Message, failure)
		}
		if !red {
			t.Fatalf("failure did not reproduce: %+v", issues)
		}
		replace(script, after, before)
		debugSavedReward(t, s, file, script, route)
		verify()
		t.Log("recorded reward checked")
		return
	}
	replace(script, before, after)
	execute(scripteditor.CommandTestFile)
	issues, _ := ctx.ScriptProblems(nil)
	found := false
	for _, issue := range issues {
		if issue.Category == "tests" && issue.Path == file && issue.Line == line && strings.Contains(issue.Message, failure) {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing duplicate reward diagnostic: %+v %+v", issues, s.App.ConsoleMessages())
	}
	ws := s.App.Workspace()
	panel, ok := ws.Panel(workspace.Console)
	logs, canFilter := panel.(interface{ Focus(string) })
	if !ok || !canFilter {
		t.Fatal("missing console")
	}
	logs.Focus(failure)
	ws.Focus(workspace.Console)
	ctx.UI.SetFocus(0)
	s.Step()
	push(t, s, key(input.KeyEnd, 0)...)
	push(t, s, key(input.KeyF1, 0)...)
	s.Step()
	help, ok := ws.Panel(docs.ID)
	if !ok || !ws.Visible(docs.ID) || help.(*docs.Panel).Address() != context.GuideTests {
		t.Fatal("missing scenario help from Console", ws.Focused(), s.App.ConsoleMessages())
	}
	ws.Focus(workspace.Console)
	s.Step()
	push(t, s, key(input.KeyEnter, 0)...)
	s.Step()
	if doc := ctx.Docs.Script(file); doc.Code.Cursor() != doc.Code.LineStart(line-1) {
		t.Fatal("Console did not return to the failed assertion", doc.Code.Cursor(), ws.Focused(), ctx.UI.Focus())
	}
	ctx.Open(context.At(file, 1, 1))
	s.Step()
	ctx.Open(context.ProblemsAt(failure))
	s.Step()
	if ws.Focused() != workspace.Problems || ctx.UI.Focus() != 0 {
		t.Fatal("problem navigation still edits Code", ws.Focused(), ctx.UI.Focus())
	}
	push(t, s, key(input.KeyDown, 0)...)
	push(t, s, key(input.KeyF1, 0)...)
	s.Step()
	p, ok := ws.Panel(docs.ID)
	if !ok || !ws.Visible(docs.ID) || p.(*docs.Panel).Address() != context.GuideTests {
		t.Fatal("missing scenario help from Problems", ws.Focused(), s.App.ConsoleMessages())
	}
	ws.Focus(workspace.Problems)
	s.Step()
	push(t, s, key(input.KeyEnter, 0)...)
	s.Step()
	if doc := ctx.Docs.Script(file); doc.Code.Cursor() != doc.Code.LineStart(line-1) {
		t.Fatal("Problems did not return to the failed assertion", doc.Code.Cursor(), doc.Code.LineStart(line-1), ws.Focused(), ctx.UI.Focus())
	}
	if !ctx.Commands.Enabled(scripteditor.CommandReviewRecording) || ctx.Commands.Enabled(scripteditor.CommandExportRecording) {
		t.Fatal("recording was not available for review")
	}
	execute(scripteditor.CommandReviewRecording)
	s.Step()
	if got, _ := filepath.Glob(filepath.Join(s.Project.Root, ".aego", "diagnostics", "*.zip")); len(got) != 0 {
		t.Fatal("preview wrote archive")
	}
	execute(scripteditor.CommandExportRecording)
	archives, _ := filepath.Glob(filepath.Join(s.Project.Root, ".aego", "diagnostics", "*.zip"))
	if len(archives) != 1 {
		t.Fatal(archives)
	}
	testName := t.Name()
	t.Run("SavedInputInNewEditor", func(t *testing.T) {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), exe, "-test.run=^"+testName+"$", "-test.v")
		cmd.Env = append(os.Environ(), "AEGO_TEST_SCENARIO_ZIP="+archives[0])
		if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte("recorded reward checked")) {
			t.Fatalf("editor replay %v: %s", err, out)
		}
	})
	ctx.Open(context.At(file, 1, 1))
	s.Step()
	replace(script, after, before)
	execute(scripteditor.CommandTestFile)
	verify()
	reproduce := func(want int) run.ScenarioResult {
		t.Helper()
		var out, errs bytes.Buffer
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "--tool", "test", "--reproduce", archives[0], "--json")
		cmd.Dir, cmd.Stdout, cmd.Stderr = s.Project.Root, &out, &errs
		rc := 0
		if err := cmd.Run(); err != nil {
			if status, ok := err.(*exec.ExitError); ok {
				rc = status.ExitCode()
			} else {
				t.Fatal(err)
			}
		}
		var suite run.TestSuite
		if rc != want || json.Unmarshal(out.Bytes(), &suite) != nil || len(suite.Scenarios) != 1 {
			t.Fatalf("%d %s %s", rc, out.String(), errs.String())
		}
		return suite.Scenarios[0]
	}
	if replay := reproduce(0); replay.Tick != 400 || len(replay.Steps) <= route.step || replay.Steps[route.step].Actual != strconv.Itoa(route.coins) {
		t.Fatal(replay)
	}
	fixture := filepath.Join(s.Project.Root, file)
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixture, append(data, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if replay := reproduce(1); replay.Frames != 0 || !strings.Contains(replay.Error, "changed since") {
		t.Fatal(replay)
	}
	if err := os.WriteFile(fixture, data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []struct{ from, to, issue string }{
		{route.inputHash, "a0d79001", "input hash mismatch"},
		{`"seed": "42"`, `"seed": "43"`, "recording identity"},
	} {
		replace(file, edit.from, edit.to)
		execute(scripteditor.CommandTestFile)
		issues, _ := ctx.ScriptProblems(nil)
		found = false
		for _, issue := range issues {
			if issue.Category == "tests" && issue.Path == file && strings.Contains(issue.Message, edit.issue) {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %s diagnostic: %+v", edit.issue, issues)
		}
		replace(file, edit.to, edit.from)
	}
}

func debugSavedReward(t *testing.T, s *edit.Session, file, script string, route airlockScenario) {
	t.Helper()
	ctx := s.App.Context()
	d := s.Scripts.Debugger()
	code := ctx.Docs.Script(script).Code
	raw := bytes.Clone(code.Bytes())
	index := bytes.Index(raw, []byte(route.statement))
	if index < 0 {
		t.Fatalf("missing %s in %s", route.statement, script)
	}
	line := 1 + bytes.Count(raw[:index], []byte("\n"))
	d.SetPoints(nil)
	pos := debugger.Position{File: script, Line: line}
	d.ToggleSource(pos, sha256.Sum256(raw))
	condition := "receipt == 0"
	if route.local == "token" {
		condition = "token > 0"
	}
	if err := d.Configure(0, debugger.Breakpoint{Position: pos, Condition: condition}); err != nil {
		t.Fatal(err)
	}
	ctx.Open(context.At(file, 1, 1))
	s.Step()
	s.Step()
	if !ctx.Commands.Enabled(scripteditor.CommandDebugRecording) {
		t.Fatal("missing saved input command")
	}
	if err := ctx.Commands.Run(scripteditor.CommandDebugRecording); err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(20 * time.Second)
	step := func() {
		t.Helper()
		if !s.Step() || time.Now().After(end) {
			t.Fatalf("recording did not advance: %+v %+v", s.App.ConsoleMessages(), d.Stopped())
		}
		time.Sleep(time.Millisecond)
	}
	step()
	for ctx.Commands.Enabled(shell.CommandRunTests) {
		step()
		push(t, s, key(input.KeyEnter, 0)...)
	}
	for !d.Waiting() && !ctx.Commands.Enabled(shell.CommandRunTests) {
		step()
	}
	stop := d.Stopped()
	if stop == nil || stop.Reason != "breakpoint" || len(stop.Stack) == 0 || stop.Stack[0].Line != line || stop.Stack[0].File != script {
		t.Fatalf("wrong stop: %+v %+v", stop, s.App.ConsoleMessages())
	}
	value, err := d.Watch(stop.ID, 0, route.local)
	n, parseErr := strconv.Atoi(value)
	if err != nil || parseErr != nil || (route.local == "receipt" && n != 0) || (route.local == "token" && n <= 0) {
		t.Fatal(condition, value, err, parseErr)
	}
	if err := ctx.Commands.Run("code.over"); err != nil {
		t.Fatal(err)
	}
	for !d.Waiting() && !ctx.Commands.Enabled(shell.CommandRunTests) {
		step()
	}
	if d.Stopped() == nil || stop.ID == d.Stopped().ID {
		t.Fatal("step did not advance")
	}
	if err := ctx.Commands.Run("code.continue"); err != nil {
		t.Fatal(err)
	}
	for !ctx.Commands.Enabled(shell.CommandRunTests) {
		step()
	}
	if d.Loaded() || d.Running || !bytes.Equal(raw, code.Bytes()) {
		t.Fatal("debugger retained world or changed script")
	}
}

func TestDebugSignalInCode(t *testing.T) {
	const file = "tests/scenarios/radio-reward.scenario.json"
	const script = "scripts/radio/receiver.aes"
	s, replace, _, verify := setupCodeFixture(t, "last-signal", script, file)
	ctx := s.App.Context()
	dbg := s.Scripts.Debugger()
	replace(script, `receipt := save.GlobalInt("arrivals", 0)`, `Repairs = Contact
                    receipt := save.GlobalInt("arrivals", 3)`)
	arrivalLine := func() int {
		buf := ctx.Docs.Script(script).Code.Bytes()
		i := bytes.Index(buf, []byte(`save.SetGlobalInt("arrivals"`))
		if i < 0 {
			t.Fatal("missing arrival instruction")
		}
		return 1 + bytes.Count(buf[:i], []byte("\n"))
	}
	line := arrivalLine()
	dbg.Toggle(debugger.Position{File: script, Line: line})
	issue := func(id string) {
		t.Helper()
		if !ctx.Commands.Enabled(id) {
			t.Fatalf("disabled: %s", id)
		}
		if err := ctx.Commands.Run(id); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(done func() bool) {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for !done() {
			if time.Now().After(deadline) || !s.Step() {
				t.Fatalf("timeout: %+v %+v %+v", dbg.Stopped(), dbg.Points, s.App.ConsoleMessages())
			}
			time.Sleep(time.Millisecond)
		}
	}
	start := func() {
		t.Helper()
		ctx.Open(context.At(file, 1, 1))
		s.Step()
		issue(scripteditor.CommandDebugScenario)
		wait(func() bool { return dbg.Waiting() || ctx.Commands.Enabled(shell.CommandRunTests) })
		st := dbg.Stopped()
		if st == nil || st.Stack[0].File != script || st.Stack[0].Line != line || ctx.Commands.Enabled(command.PlayStart) {
			t.Fatalf("wrong stop: %+v %+v", st, s.App.ConsoleMessages())
		}
	}
	restart := func() {
		wait(func() bool { return ctx.Commands.Enabled(shell.CommandRunTests) })
		if dbg.Running || dbg.Stopped() != nil || !ctx.Commands.Enabled(command.PlayStart) {
			t.Fatal("debugger still owns test world")
		}
	}
	start()
	st := dbg.Stopped()
	stack, err := dbg.Stack()
	if err != nil || st.Time == nil || st.Time.Tick == 0 || st.Time.Updates == 0 || stack.Time == nil || *stack.Time != *st.Time {
		t.Fatal("missing scenario clock", st.Time, stack.Time, err)
	}
	if got, err := dbg.Watch(st.ID, 0, "receipt"); err != nil || got != "3" {
		t.Fatalf("watch on edited script %q %v", got, err)
	}
	checkStoppedAsset(t, s, script)
	issue("code.over")
	wait(dbg.Waiting)
	if dbg.Stopped().ID == st.ID || dbg.Stopped().Time == nil || *dbg.Stopped().Time != *st.Time {
		t.Fatal("step should reach a new instruction in the same game frame")
	}
	if _, err := dbg.Watch(st.ID, 0, "receipt"); err == nil {
		t.Fatal("stale stop")
	}
	issue(scripteditor.CommandStopScenario)
	restart()
	replace(script, `Repairs = Contact
                    receipt := save.GlobalInt("arrivals", 3)`, `receipt := save.GlobalInt("arrivals", 0)`)
	line = arrivalLine()
	start()
	issue("code.continue")
	restart()
	verify()
	start()
	// Closing at a suspended instruction must also free the isolated game.
}

func TestCodeSelectsCaller(t *testing.T) {
	const script = "scripts/demo/reward.aes"
	s, replace, runFile, verify := setupCodeScenario(t)
	ctx := s.App.Context()
	replace(script, "Coins += 5", "Coins += Bonus(4)")
	replace(script, "script Reward {", "type Pair struct {\n\tA int\n\tB int\n}\nfunc Bonus(value int) int {\n\tvar points []Pair\n\tpoints = append(points, Pair{A: 3, B: 7})\n\tdata := []int{1,2}\n\tfor i:=2; i<512; i++ { data=append(data,i) }\n\treturn value+data[0]\n}\n\nscript Reward {")
	d := s.Scripts.Debugger()
	ctx.Open(context.At(script, 14, 9))
	s.Step()
	s.Step()
	run := func(cmd string) {
		t.Helper()
		if !ctx.Commands.Enabled(cmd) {
			t.Fatalf("%s unavailable, stopped %+v", cmd, d.Stopped())
		}
		if err := ctx.Commands.Run(cmd); err != nil {
			t.Fatal(cmd, err)
		}
	}
	wait := func(done func() bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for !done() {
			if !s.Step() || time.Now().After(deadline) {
				t.Fatalf("timeout %+v %v", d.Stopped(), s.App.ConsoleMessages())
			}
			time.Sleep(time.Millisecond)
		}
	}
	run("code.breakpoint")
	if len(d.Points) != 1 || d.Points[0].Bound || !d.Points[0].AwaitingSource {
		t.Fatal("draft breakpoint bound to saved file", d.Points)
	}
	ctx.Open(context.At("tests/scenarios/single-reward.scenario.json", 1, 1))
	s.Step()
	s.Step()
	run(scripteditor.CommandDebugScenario)
	wait(func() bool { return d.Waiting() || ctx.Commands.Enabled(shell.CommandRunTests) })
	s.Step()
	s.Step()
	st := d.Stopped()
	if st == nil || len(st.Stack) != 2 {
		t.Fatal(st, s.App.ConsoleMessages())
	}
	if got, err := d.Watch(st.ID, 0, "value"); err != nil || got != "4" {
		t.Fatal(got, err)
	}
	p := s.Engine.Platform().(*headless.Platform)
	keys := func(list ...input.Scancode) {
		t.Helper()
		for _, key := range list {
			for _, event := range []platform.EventKind{platform.EvKeyDown, platform.EvKeyUp} {
				p.Push(platform.Event{Kind: event, Key: input.KeyEvent{Scan: key}})
				s.Step()
			}
		}
	}
	inspect := func(query string, want string, list ...input.Scancode) {
		t.Helper()
		run("code.locals")
		s.Step()
		s.Step()
		for _, ev := range typed(query) {
			p.Push(ev)
		}
		s.Step()
		keys(list...)
		run("code.pin_watch")
		s.Step()
		panel, ok := s.App.Workspace().Panel(watch.ID)
		if !ok {
			t.Fatal("missing watch panel")
		}
		exprs := panel.(*watch.Panel).Exprs()
		if len(exprs) == 0 || exprs[len(exprs)-1] != "$"+want {
			t.Fatalf("wanted %s in %v", want, exprs)
		}
	}
	doc := ctx.Docs.Script(script)
	source := bytes.Clone(doc.Code.Bytes())
	const expression = "value+data[0]"
	selectText := func(line, column int, want string) {
		t.Helper()
		ctx.Open(context.At(script, line, column))
		s.Step()
		s.Step()
		for range len(want) {
			push(t, s, key(input.KeyRight, input.ModShift)...)
		}
		if got := doc.Code.Selected(); got != want {
			t.Fatalf("selected %q, want %q", got, want)
		}
	}
	for _, tc := range []struct {
		line int
		expr string
	}{{12, "data := []int{1,2}"}, {13, "append(data,i)"}} {
		line := bytes.Split(source, []byte("\n"))[tc.line-1]
		selectText(tc.line, 1+bytes.Index(line, []byte(tc.expr)), tc.expr)
		if err := ctx.Commands.Run("code.watch_selection"); err == nil || d.Stopped() != st {
			t.Fatal("accepted unsafe selection", tc.expr)
		}
	}
	selectText(14, 9, expression)
	replace(script, "value+data[0]", "value+data[1]")
	if ctx.Commands.Enabled("code.watch_selection") || ctx.Commands.Run("code.run_to_cursor") == nil || !d.Waiting() {
		t.Fatal("accepted a position from a modified file")
	}
	replace(script, "value+data[1]", expression)
	rev := doc.Code.Rev()
	selectText(14, 9, expression)
	run("code.watch_selection")
	panel, ok := s.App.Workspace().Panel(watch.ID)
	if !ok {
		t.Fatal("missing Watch panel")
	}
	pinned := panel.(*watch.Panel).Exprs()
	if len(pinned) != 1 || pinned[0] != "$"+expression {
		t.Fatal(pinned)
	}
	if got, err := d.Watch(st.ID, 0, expression); err != nil || got != "5" {
		t.Fatal(got, err)
	}
	inspect("points", "points[0].B", input.KeyTab, input.KeyDown, input.KeyTab, input.KeyEnd, input.KeyEnter)
	if got, err := d.Watch(st.ID, 0, "points[0].B"); err != nil || got != "7" {
		t.Fatal(got, err)
	}
	inspect("data", "data[511]", input.KeyTab, input.KeyPageDown, input.KeyEnd, input.KeyEnter)
	if got, err := d.Watch(st.ID, 0, "data[511]"); err != nil || got != "511" {
		t.Fatal(got, err)
	}
	run("code.call_stack")
	s.Step()
	s.Step()
	keys(input.KeyDown, input.KeyEnter)
	s.Step()
	if d.Selected != 1 || d.Stopped() != st {
		t.Fatal("wrong stop or frame", d.Selected, d.Stopped())
	}
	if got, err := d.Watch(st.ID, d.Selected, "self.Coins"); err != nil || got != "7" {
		t.Fatal(got, err)
	}
	inspect("self.Coins", "self.Coins", input.KeyEnter)
	if rev != doc.Code.Rev() || !bytes.Equal(source, doc.Code.Bytes()) {
		t.Fatal("debugger input leaked into the source buffer")
	}
	run("code.continue")
	wait(func() bool { return ctx.Commands.Enabled(shell.CommandRunTests) })
	if _, err := d.Watch(st.ID, 1, "self.Coins"); err == nil || ctx.Commands.Enabled("code.call_stack") || ctx.Commands.Enabled("code.locals") || ctx.Commands.Enabled("code.watch_selection") {
		t.Fatal("accepted stale stop")
	}
	for _, msg := range s.App.ConsoleMessages() {
		if strings.Contains(msg.Text, "PASS single-reward") {
			t.Fatal("the draft changed during the run")
		}
	}
	ctx.Open(context.At("tests/scenarios/single-reward.scenario.json", 1, 1))
	s.Step()
	runFile(scripteditor.CommandTestFile)
	verify()
}

func TestCodeStopFilters(t *testing.T) {
	const script = "scripts/demo/reward.aes"
	const scenario = "tests/scenarios/single-reward.scenario.json"
	s, _, _, verify := setupCodeScenario(t)
	ctx := s.App.Context()
	d := s.Scripts.Debugger()
	issue := func(cmd string) {
		t.Helper()
		if err := ctx.Commands.Run(cmd); err != nil {
			t.Fatal(cmd, err)
		}
		s.Step()
		s.Step()
	}
	wait := func(done func() bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for !done() {
			if !s.Step() || time.Now().After(deadline) {
				t.Fatal(s.App.ConsoleMessages(), d.Stopped())
			}
			time.Sleep(time.Millisecond)
		}
	}
	ctx.Open(context.At(script, 1, 1))
	s.Step()
	s.Step()
	doc := ctx.Docs.Script(script)
	rev := doc.Code.Rev()
	issue(scripteditor.CommandStopFilter)
	push(t, s, typed("Granted")...)
	push(t, s, key(input.KeyEnter, 0)...)
	if f := d.Filter(); f.Kind != "signal" || f.Name != "Granted" || doc.Code.Rev() != rev {
		t.Fatal(f, d.FilterOptions(), doc.Code.Rev(), rev)
	}
	ctx.Open(context.At(scenario, 1, 1))
	s.Step()
	issue(scripteditor.CommandDebugScenario)
	wait(func() bool { return d.Waiting() || ctx.Commands.Enabled(shell.CommandRunTests) })
	st := d.Stopped()
	if st == nil || st.Reason != "signal" || st.Detail != "Granted" || st.Stack[0].Line != 15 || st.Stack[0].Node == "" {
		t.Fatal(st, s.App.ConsoleMessages())
	}
	if v, err := d.Watch(st.ID, 0, "self.Coins"); err != nil || v != "12" {
		t.Fatal(v, err)
	}
	s.Step()
	issue(scripteditor.CommandStopFilter)
	push(t, s, key(input.KeyHome, 0)...)
	push(t, s, key(input.KeyEnter, 0)...)
	if d.Filter() != (debugger.Filter{}) || d.Stopped() != st {
		t.Fatal("clearing the filter changed the stop")
	}
	issue("code.continue")
	wait(func() bool { return ctx.Commands.Enabled(shell.CommandRunTests) })
	if doc.Code.Rev() != rev {
		t.Fatal("filter typed into script")
	}
	verify()
}

func TestCodeDeveloperHelp(t *testing.T) {
	s, replace, run, verify := setupCodeScenario(t)
	ctx := s.App.Context()
	ws := s.App.Workspace()
	panel, ok := ws.Panel(docs.ID)
	if !ok {
		t.Fatal("documentation unavailable")
	}
	help := panel.(*docs.Panel)
	const file = "tests/scenarios/single-reward.scenario.json"
	replace(file, `"version": 1`, `"version":  1`)
	ctx.Open(context.At(file, 1, 1))
	s.Step()
	show := func(want string) {
		t.Helper()
		s.Step()
		if _, ok := ws.Tree.PanelRect(docs.ID); !ok || help.Address() != want {
			t.Fatalf("want %s, got %s, active %s", want, help.Address(), ws.Focused())
		}
	}
	push(t, s, key(input.KeyF1, 0)...)
	show(context.GuideTests)
	const script = "scripts/demo/reward.aes"
	ctx.Open(context.At(script, 1, 1))
	s.Step()
	if err := ctx.Commands.RunFromSearch(scripteditor.CommandGuide); err != nil {
		t.Fatal(err)
	}
	show(context.GuideDebug)
	push(t, s, key(input.KeyP, input.PrimaryMod()|input.ModShift)...)
	push(t, s, typed("editor#debug-a-recorded-game")...)
	push(t, s, key(input.KeyEnter, 0)...)
	show(context.GuideReplay)
	ws.Focus(workspace.Profiler)
	s.Step()
	push(t, s, key(input.KeyF1, 0)...)
	show(context.GuideProfile)
	if !ctx.Docs.Script(file).Dirty() {
		t.Fatal("lost unsaved scenario")
	}
	ctx.Open(context.At(file, 1, 1))
	s.Step()
	run(scripteditor.CommandTestFile)
	verify()
}

func TestCodeCancelRender(t *testing.T) {
	s, _, run, verify := setupCodeScenario(t)
	ctx := s.App.Context()
	if err := ctx.Commands.Run(scripteditor.CommandRenderScenario); err != nil {
		t.Fatal(err)
	}
	if !ctx.Commands.Enabled(scripteditor.CommandStopScenario) {
		t.Fatal("stop unavailable")
	}
	if err := ctx.Commands.Run(scripteditor.CommandStopScenario); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !ctx.Commands.Enabled(shell.CommandRunTests) {
		if time.Now().After(deadline) {
			t.Fatal("cancel never completed")
		}
		s.Step()
		time.Sleep(time.Millisecond)
	}
	if ctx.Commands.Enabled(scripteditor.CommandStopScenario) {
		t.Fatal("stop remains active")
	}
	for _, entry := range s.App.ConsoleMessages() {
		if strings.Contains(entry.Text, "PASS single-reward") || strings.Contains(entry.Text, "FAIL single-reward") || strings.Contains(entry.Text, "context canceled") {
			t.Fatal(entry)
		}
	}
	if files, _ := filepath.Glob(filepath.Join(ctx.Project.Root, ".aego/cache/runs/*")); len(files) != 0 {
		t.Fatal(files)
	}
	run(scripteditor.CommandTestFile)
	verify()
}
