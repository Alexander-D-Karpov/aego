package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/project"
)

const phaseFile = "tests/scenarios/single-reward.scenario.json"
const arrivalScene = "77893a53170cd74d2864724cee8c7002"

func phaseProject(t *testing.T) *project.Project {
	t.Helper()
	root := copyExample(t, "scriptreload")
	file := filepath.Join(root, "scenes/reward.aescene")
	sc, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	portal := `
  node "7513225661fe4a7db47eb258a3900042" name="Exit" enabled=true layers=1 {
    transform { position=[2, 0] rotation=0 scale=[1, 1] }
    component "tiles.Portal2D" version=1 {
      targetScene=asset("` + arrivalScene + `")
    }
  }
}
`
	end := bytes.LastIndexByte(sc, '}')
	if end < 0 {
		t.Fatal("missing scene footer")
	}
	sc = append(sc[:end], portal...)
	if err := os.WriteFile(file, sc, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

const phasePlan = `{
  "version":1, "id":"single-reward", "project":"scriptreload", "scene":"scenes/reward.aescene",
  "seed":"73", "modules":["input","tiles","script"], "fixedHz":60, "maxFrames":55,
  "steps":[
    {"frame":5, "phase":"before", "pause":true},
    {"frame":6, "phase":"after", "assert":{"script":"Player.Reward.Coins", "equals":"7"}},
    {"frame":8, "phase":"before", "pause":false},
    {"tick":12, "phase":"before", "assert":{"script":"Player.Reward.Coins", "equals":"7"}},
    {"tick":12, "phase":"before", "action":"horizontal", "player":1, "down":true},
    {"tick":12, "phase":"after", "assert":{"script":"Player.Reward.Coins", "equals":"12"}},
    {"tick":12, "phase":"after", "assert":{"signal":"Granted", "count":1}},
    {"frame":15, "phase":"after", "assert":{"scene":"` + arrivalScene + `", "withinFrames":27}}
  ]
}`

func TestScenarioPhaseCLI(t *testing.T) {
	checkScenarioPhaseCLI(t, phaseProject(t))
	if runtime.GOOS != "windows" && runtime.GOOS != "js" {
		t.Run("project-alias", func(t *testing.T) {
			alias := filepath.Join(t.TempDir(), "project")
			if err := os.Symlink(phaseProject(t).Root, alias); err != nil {
				t.Fatal(err)
			}
			p, err := project.Load(alias)
			if err != nil {
				t.Fatal(err)
			}
			checkScenarioPhaseCLI(t, p)
		})
	}
}

func checkScenarioPhaseCLI(t *testing.T, p *project.Project) {
	t.Helper()
	runPlan := func(src string, want int) run.ScenarioResult {
		t.Helper()
		if err := os.WriteFile(filepath.Join(p.Root, phaseFile), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
		var out, diag bytes.Buffer
		code := run.Tool(p, []string{"test", "--scenario", "single-reward", "--json"}, &out, &diag)
		var suite run.TestSuite
		if json.Unmarshal(out.Bytes(), &suite) != nil || len(suite.Scenarios) != 1 || code != want {
			t.Fatal(code, out.String(), diag.String())
		}
		return suite.Scenarios[0]
	}
	r := runPlan(phasePlan, 0)
	for i, s := range r.Steps {
		t.Log(s.Step, s.Frame, s.Tick, s.Kind, s.Phase, s.Actual)
		if s.Step != i+1 || s.Failed {
			t.Fatal(s)
		}
	}
	if len(r.Steps) != 8 || r.Steps[1].Tick != 4 || r.Steps[3].Tick != 11 || r.Steps[3].Frame != 15 || r.Steps[3].Actual != "7" || r.Steps[5].Tick != 12 || r.Steps[5].Frame != 15 || r.Steps[5].Actual != "12" || r.Steps[7].Frame != 35 || r.Steps[7].Tick != 32 || r.Steps[7].Actual != arrivalScene {
		t.Fatal(r)
	}
	wrong := strings.Replace(phasePlan, arrivalScene, "17893a53170cd74d2864724cee8c7002", 1)
	timeout := runPlan(wrong, 1)
	if timeout.Code != "scenario.wait_timeout" || timeout.Step != 8 || timeout.Line != 12 || timeout.Frames != 42 || timeout.Actual != arrivalScene {
		t.Fatal(timeout)
	}
	paused := runPlan(strings.Replace(phasePlan, "false", "true", 1), 1)
	if paused.Code != "scenario.frame_limit" || paused.Step != 4 || paused.Tick != 4 || paused.Frames != 55 {
		t.Fatal(paused)
	}
}

func TestScenarioPhaseEditor(t *testing.T) {
	p := phaseProject(t)
	s, replace, execute, verify := openCodeFixture(t, p, "scripts/demo/reward.aes", phaseFile)
	base := string(s.App.Context().Docs.Script(phaseFile).Code.Bytes())
	replace(phaseFile, base, phasePlan)
	execute(scripteditor.CommandTestFile)
	verify()
	for _, tc := range []struct {
		from, to, code, detail string
		line                   int
	}{
		{arrivalScene, "17893a53170cd74d2864724cee8c7002", "scenario.wait_timeout", "after, frame 42, tick 39", 12},
		{`"pause":false`, `"pause":true`, "scenario.frame_limit", "tick 4, paused true", 8},
		{`"equals":"7"`, `"equals":"6"`, "scenario", "after, frame 6, tick 4", 6},
		{`"before", "assert":{"script":"Player.Reward.Coins", "equals":"7"`, `"before", "assert":{"script":"Player.Reward.Coins", "equals":"6"`, "scenario", "before, frame 15, tick 11", 8},
		{`"equals":"12"`, `"equals":"13"`, "scenario", "after, frame 15, tick 12", 10},
	} {
		bad := strings.Replace(phasePlan, tc.from, tc.to, 1)
		replace(phaseFile, phasePlan, bad)
		execute(scripteditor.CommandTestFile)
		found := false
		issues, _ := s.App.Context().ScriptProblems(nil)
		for _, issue := range issues {
			if issue.Code == tc.code && issue.Line == tc.line && issue.Path == phaseFile && issue.Error && strings.Contains(issue.Message, tc.detail) {
				found = true
				t.Log(issue.Line, issue.Code, issue.Message)
			}
		}
		if !found {
			t.Fatal(tc, issues, s.App.ConsoleMessages())
		}
		replace(phaseFile, bad, phasePlan)
	}
}
