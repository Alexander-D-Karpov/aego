//go:build !aego_runtime && (!js || aego_scenario)

package storyreplay_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/diagnostics/summary"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/harness"
)

const receiverFile = "scripts/radio/receiver.aes"

type incident struct {
	branch, scenario, confirmation, status string
	coins, grants                          int
}

func TestAirlockIncident(t *testing.T) {
	for _, tc := range []incident{
		{"open", "radio-reward", `save.SetGlobalInt("arrivals", receipt + 1)`, "Completed", 12, 1},
		{"seal", "radio-sealed", `sequence.Choose(film, sequence.Token(film), "seal")`, "Sealed", 7, 0},
	} {
		t.Run(tc.branch, tc.check)
	}
}

func incidentProject(t *testing.T) *project.Project {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join("..", "..", "examples", "last-signal")
	for _, name := range []string{"assets", "scenes", "scripts", "tests"} {
		if err := os.CopyFS(filepath.Join(dir, name), os.DirFS(filepath.Join(src, name))); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(src, "project.aego"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "project.aego"), data, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (tc incident) check(t *testing.T) {
	p := incidentProject(t)
	path := filepath.Join(p.Root, receiverFile)
	clean, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// A delayed confirmation pays twice only in the private copy.
	const delayed = `    func ConfirmDelivery(confirmed bool) coroutine {
        extra := 5
        yield wait(0.05)
        if confirmed {
            save.SetGlobalInt("coins", save.GlobalInt("coins", 7) + extra)
        }
    }

`
	if bytes.Count(clean, []byte(tc.confirmation)) != 1 || bytes.Count(clean, []byte("    func Ready()")) != 1 {
		t.Fatal("ambiguous injection site")
	}
	src := strings.Replace(string(clean), tc.confirmation, tc.confirmation+"\n                start ConfirmDelivery(true)", 1)
	src = strings.Replace(src, "    func Ready()", delayed+"    func Ready()", 1)
	if err = os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	file := "tests/scenarios/" + tc.scenario + ".scenario.json"
	suite, err := run.RunTests(p, map[string][]byte{}, harness.Options{File: file}, io.Discard)
	if err != nil || suite.Failed != 1 || len(suite.Scenarios) != 1 {
		t.Fatal(suite, err)
	}
	result := suite.Scenarios[0]
	tc.checkBalance(t, result, false)
	t.Logf("airlock %s/defect checked", tc.branch)

	review := result.Review()
	if review == nil || strings.Contains(review.Archive.Text(), p.Root) {
		t.Fatal("missing or unredacted report")
	}
	archive, err := review.Archive.Save(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	report, tape, err := summary.ReadScenario(archive, engine.Version)
	if err != nil || !report.Failed || report.ID != tc.scenario || report.Tick != 400 || report.Step != result.Step || fmt.Sprintf("%x", sha256.Sum256(tape)) != report.Recording {
		t.Fatal(report, err)
	}
	t.Logf("airlock %s/report checked", tc.branch)
	tc.debug(t, p, file, src, &report, tape)
	t.Logf("airlock %s/stop checked", tc.branch)
	t.Logf("airlock %s/reproduce checked", tc.branch)
	tc.replay(t, p, archive, false)
	t.Logf("airlock %s/red checked", tc.branch)
	if err = os.WriteFile(path, clean, 0600); err != nil {
		t.Fatal(err)
	}
	fixed, err := project.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	tc.replay(t, fixed, archive, true)
	t.Logf("airlock %s/patch checked", tc.branch)
	t.Logf("airlock %s/green checked", tc.branch)
}

func (tc incident) checkBalance(t *testing.T, r run.ScenarioResult, fixed bool) {
	t.Helper()
	want := map[string]string{"global.coins": strconv.Itoa(tc.coins), "global.status": tc.status}
	if fixed {
		want["global.rewardCount"] = strconv.Itoa(tc.grants)
		want["global.gateOpen"] = strconv.FormatBool(tc.grants == 1)
		if tc.grants == 1 {
			want["global.arrivals"] = "1"
		}
	} else {
		want["global.coins"] = strconv.Itoa(tc.coins + 5)
	}
	for _, step := range r.Steps {
		if val, ok := want[step.Target]; ok {
			if step.Actual != val || step.Failed != (!fixed && step.Target == "global.coins") {
				t.Fatal(step)
			}
			delete(want, step.Target)
		}
	}
	if len(want) != 0 || r.ID != tc.scenario || r.Tick != 400 || (r.Error == "") != fixed {
		t.Fatalf("missing %v, result %+v", want, r)
	}
}

func (tc incident) replay(t *testing.T, p *project.Project, archive string, fixed bool) {
	t.Helper()
	var out, stderr bytes.Buffer
	code := run.Tool(p, []string{"test", "--reproduce", archive, "--json"}, &out, &stderr)
	var suite run.TestSuite
	want := 1
	if fixed {
		want = 0
	}
	if code != want || json.Unmarshal(out.Bytes(), &suite) != nil || len(suite.Scenarios) != 1 {
		t.Fatalf("%d %s %s", code, out.String(), stderr.String())
	}
	tc.checkBalance(t, suite.Scenarios[0], fixed)
}

func (tc incident) debug(t *testing.T, p *project.Project, file, src string, report *summary.Scenario, tape []byte) {
	t.Helper()
	var d debugger.Session
	prefix, _, ok := strings.Cut(src, "yield wait(0.05)")
	if !ok {
		t.Fatal("missing receipt delay")
	}
	pos := debugger.Position{File: receiverFile, Line: strings.Count(prefix, "\n") + 1}
	d.ToggleSource(pos, sha256.Sum256([]byte(src)))
	if err := d.Configure(0, debugger.Breakpoint{Position: pos, Condition: "confirmed && extra == 5"}); err != nil {
		t.Fatal(err)
	}
	stopped := 0
	waiting := false
	yield := func() bool {
		if !d.Waiting() {
			if f := d.Suspended(); f != nil && strings.Contains(f.Function, "ConfirmDelivery") && strings.Contains(d.PendingStep(), "wait(") {
				waiting = true
			}
			return true
		}
		stop := d.Stopped()
		stack, err := d.Stack()
		if err != nil || len(stack.Frames) == 0 || stack.Frames[0].File != receiverFile || !strings.Contains(stack.Frames[0].Function, "ConfirmDelivery") {
			t.Fatal(stack, err)
		}
		if val, err := d.Watch(stop.ID, 0, "extra"); err != nil || val != "5" {
			t.Fatal(val, err)
		}
		line := stack.Frames[0].Line
		if stopped == 0 && (stop.Reason != "breakpoint" || line != pos.Line) {
			t.Fatal(stop.Reason, stack)
		}
		cmd := debugger.Over
		if line == pos.Line+2 {
			cmd = debugger.Continue
		}
		if stopped >= 3 || line != pos.Line+stopped {
			t.Fatal(stopped, stack)
		}
		stopped++
		if err = d.Resume(stop.ID, cmd, 0, debugger.Position{}); err != nil {
			t.Fatal(err)
		}
		return true
	}
	suite, err := run.DebugScenario(p, file, report, tape, &d, yield)
	if err != nil || suite.Failed != 1 || len(suite.Scenarios) != 1 || !waiting || stopped != 3 || d.Waiting() || d.Running {
		t.Fatalf("stops %d wait %v: %+v %v", stopped, waiting, suite, err)
	}
	tc.checkBalance(t, suite.Scenarios[0], false)
}
