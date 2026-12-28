package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/scenario"
)

func TestLastSignalUIFixtures(t *testing.T) {
	p, err := project.Load(copyExample(t, "last-signal"))
	if err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	if code := run.Tool(p, []string{"test"}, &out, &diagnostics); code != 0 {
		for _, line := range bytes.Split(diagnostics.Bytes(), []byte("\n")) {
			if len(line) > 0 && line[0] != '{' {
				t.Log(string(line))
			}
		}
		t.Fatalf("aego test exited %d", code)
	}
	for _, name := range []string{"decline", "history", "keys", "reading", "ru", "save"} {
		if !bytes.Contains(out.Bytes(), []byte("PASS "+name+".ui.json ")) {
			t.Errorf("missing UI walkthrough %q", name)
		}
	}
}

func TestGameUIScreenDiagnosticReplay(t *testing.T) {
	root := copyExample(t, "ui-coop")
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile(filepath.Join("testdata", "ui", "blocked.ui.json"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := run.RunUIFixture(p, fixture, 12)
	if err == nil || first.Step != 2 || first.Seed != 1405 || len(first.Hits) == 0 || len(first.Focus) == 0 || len(first.Tree) == 0 || len(first.Receipts) == 0 {
		t.Fatalf("missing evidence step=%d hits=%d focus=%d tree=%d trace=%d err=%v", first.Step, len(first.Hits), len(first.Focus), len(first.Tree), len(first.Receipts), err)
	}
	details, _ := json.Marshal(first)
	if bytes.Contains(details, []byte("Call sign")) || bytes.Contains(details, []byte("Station settings")) {
		t.Fatal("dump contains widget text")
	}
	again, err := run.RunUIFixture(p, fixture, 12)
	if err == nil || !reflect.DeepEqual(first, again) {
		t.Fatal("failure did not repeat", err)
	}
	fixed := bytes.Replace(fixture, []byte(`"want":"true"`), []byte(`"want":"false"`), 1)
	if _, err = run.RunUIFixture(p, fixed, 12); err != nil {
		t.Fatal(err)
	}
	scenario, err := os.ReadFile(filepath.Join(root, "tests", "ui", "station.ui.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = run.RunUIFixture(p, scenario, 60); err != nil {
		t.Fatal(err)
	}
	pair, err := os.ReadFile(filepath.Join(root, "tests", "ui", "relay.ui.json"))
	if err != nil {
		t.Fatal(err)
	}
	report, err := run.RunUIFixture(p, pair, 200)
	if err != nil || report.Layout != "vertical" || report.Owner != 0 || len(report.Seats) != 2 || report.Seats[1].Camera != "seat1" || report.Seats[0].Area.W != 640 || report.Seats[1].Area.W != 641 {
		t.Fatal(err, report.Seats)
	}
}

func TestUIFixtureInCode(t *testing.T) {
	const file = "tests/ui/keys.ui.json"
	s, replace, execute, verify := setupCodeFixture(t, "last-signal", file, file)
	ctx := s.App.Context()
	if !ctx.Commands.Enabled(scripteditor.CommandTestFile) || ctx.Commands.Enabled(scripteditor.CommandDebugScenario) || !ctx.Commands.Enabled(scripteditor.CommandScenarioPlan) {
		t.Fatal("wrong commands for a UI test")
	}
	replace(file, `"want":"Answer"`, "\n"+`"want":"Wrong"`)
	execute(scripteditor.CommandScenarioPlan)
	s.Step()
	s.Step()
	push(t, s, typed("Wrong")...)
	push(t, s, key(input.KeyEnter, 0)...)
	s.Step()
	doc := ctx.Docs.Script(file)
	if doc.Code.Cursor() != doc.Code.LineStart(3) {
		t.Fatal("plan did not use the dirty UI fixture")
	}
	ctx.Open(context.At(file, 1, 1))
	s.Step()
	execute(scripteditor.CommandTestFile)
	issues, _ := ctx.ScriptProblems(nil)
	match := false
	for _, issue := range issues {
		if issue.Path == file && issue.Line == 4 && issue.Category == "tests" && strings.Contains(issue.Message, "step 3 (wait)") {
			match = true
		}
	}
	if !match {
		t.Fatal("unsaved step failed without a source link", issues, s.App.ConsoleMessages())
	}
	execute(scripteditor.CommandTestResults)
	s.Step()
	s.Step()
	push(t, s, typed("Wrong")...)
	push(t, s, key(input.KeyEnter, 0)...)
	s.Step()
	s.Step()
	if doc.Code.Cursor() != doc.Code.LineStart(3) || !doc.Dirty() {
		t.Fatal("step search did not select the failing line", doc.Code.Cursor(), doc.Code.LineStart(3))
	}
	replace(file, `"want":"Wrong"`, `"want":"Answer"`)
	s.Step()
	issues, _ = ctx.ScriptProblems(nil)
	for _, issue := range issues {
		if issue.Path == file && issue.Category == "tests" {
			t.Fatal("stale failure", issue)
		}
	}
	execute(scripteditor.CommandTestFile)
	verify()
}

func TestUIFixtureByFile(t *testing.T) {
	root := copyExample(t, "last-signal")
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	const file = "tests/ui/keys.ui.json"
	check := func(code int) run.UITest {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if got := run.Tool(p, []string{"test", "--file", file, "--json"}, &stdout, &stderr); got != code {
			t.Fatal(got, stderr.String(), stdout.String())
		}
		var suite run.TestSuite
		if err := json.Unmarshal(stdout.Bytes(), &suite); err != nil || len(suite.UI) != 1 || suite.Scripts != nil || len(suite.Scenarios) != 0 || suite.Failed != code || suite.Passed != 1-code {
			t.Fatal(err, stdout.String())
		}
		item := suite.UI[0]
		if item.File != "keys.ui.json" || item.Seed != 1506 || len(item.Results) != item.Steps || item.Steps < 3 {
			t.Fatal(item)
		}
		return item
	}
	good := check(0)
	if a := good.Results[2]; a.Line != 4 || a.Step != 3 || a.Kind != "wait" || a.Target != "text" || a.Expected != "Answer" || a.Actual != "Answer" || a.Failed || a.Frame == 0 {
		t.Fatal(a)
	}
	path := filepath.Join(root, file)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	var plan scenario.Plan
	live := run.InspectScenario(p.Module, file, raw)
	code := run.Tool(p, []string{"test", "--file", file, "--plan", "--json"}, &out, &diag)
	if code != 0 || json.Unmarshal(out.Bytes(), &plan) != nil || !reflect.DeepEqual(plan, live) || len(plan.Steps) != len(good.Results) || plan.FPS != 60 || plan.Seed != "1506" || plan.Steps[2].WithinFrames != 30 {
		t.Fatal(code, out.String(), diag.String(), live)
	}
	for i, op := range plan.Steps {
		got := good.Results[i]
		if op.Line != got.Line || op.Phase != got.Phase || op.Kind != got.Kind || op.Value != got.Value || op.Target != got.Target {
			t.Fatal(i, op, got)
		}
	}
	if err = os.WriteFile(path, bytes.Replace(raw, []byte("Answer"), []byte("Wrong"), 1), 0600); err != nil {
		t.Fatal(err)
	}
	bad := check(1)
	if a := bad.Results[2]; bad.Line != 4 || bad.Steps != 3 || !a.Failed || a.Expected != "Wrong" || a.Actual != "Answer" || a.Tick != bad.Tick || a.Frame != bad.Frames {
		t.Fatal(bad)
	}
	broken := bytes.Replace(raw, []byte(`"frames":30`), []byte(`"frames":true`), 1)
	if err := os.WriteFile(path, broken, 0600); err != nil {
		t.Fatal(err)
	}
	if invalid := run.InspectScenario(p.Module, file, broken); invalid.Line != 4 || invalid.Error == "" || len(invalid.Steps) != 0 {
		t.Fatal(invalid)
	}
	out.Reset()
	var failed run.TestSuite
	if run.Tool(p, []string{"test", "--file", file, "--json"}, &out, &diag) != 1 || json.Unmarshal(out.Bytes(), &failed) != nil || len(failed.UI) != 1 || failed.UI[0].Steps != 0 || failed.UI[0].Line != 4 {
		t.Fatal(out.String())
	}
	for _, arg := range []string{"--seed", "--case", "--run", "--variant", "--budget"} {
		var out bytes.Buffer
		if got := run.Tool(p, []string{"test", "--file", file, arg, "1"}, &out, &out); got != 2 || !strings.Contains(out.String(), arg) {
			t.Fatal(got, out.String())
		}
	}
}
