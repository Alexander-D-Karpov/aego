package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/scenario"
)

func (plan Scenario) identity(module, id string) (uint64, error) {
	if plan.Project != module || plan.ID != id {
		return 0, errors.New("scenario ID or project module mismatch")
	}
	seed, err := strconv.ParseUint(plan.Seed, 10, 64)
	if err != nil || seed == 0 || strconv.FormatUint(seed, 10) != plan.Seed {
		return 0, errors.New("expected a positive decimal seed string")
	}
	return seed, nil
}

// InspectScenario reads only the current document. Asset resolution belongs to execution.
func InspectScenario(module, file string, source []byte) scenario.Plan {
	if strings.HasPrefix(file, "tests/ui/") {
		return inspectUI(file, source)
	}
	id, err := scenarioFileID(file)
	if err != nil {
		return scenario.Plan{Version: 1, Line: 1, Error: err.Error()}
	}
	result := ScenarioResult{ID: id, Line: 1}
	p, err := parsePlan(source, &result)
	if err == nil {
		_, err = p.identity(module, id)
	}
	if err != nil {
		return scenario.Plan{Version: 1, ID: id, Line: result.Line, Error: err.Error()}
	}
	out := scenario.Plan{Version: p.Version, ID: p.ID, Scene: p.Scene, Seed: p.Seed, FixedHz: p.FixedHz, MaxFrames: p.MaxFrames, NeedsRender: p.Movie != nil}
	for i, s := range p.Steps {
		out.NeedsRender = out.NeedsRender || s.Capture != ""
		out.Steps = append(out.Steps, s.describe(p.lines[i]))
	}
	return out
}

func (s ScenarioStep) describe(line int) scenario.Step {
	step := scenario.Step{Line: line, Frame: s.Frame, Tick: s.Tick, Phase: s.Phase, Kind: s.kind()}
	switch {
	case s.Action != "":
		step.Target, step.Value = fmt.Sprintf("P%d %s", s.Player, s.Action), strconv.FormatBool(*s.Down)
	case s.Pause != nil:
		step.Value = strconv.FormatBool(*s.Pause)
	case s.Mark != "":
		step.Target = s.Mark
	case s.Capture != "":
		step.Target = s.Capture
	case s.UI != nil:
		step.Target, step.Value = s.UI.At.Element+"."+s.UI.Name, s.UI.Want
	case s.Assert != nil:
		a := s.Assert
		step.WithinFrames = a.WithinFrames
		switch {
		case a.Script != "":
			step.Target, step.Value = a.Script, a.Equals
		case a.Model != "":
			step.Target = a.Model
		case a.Scene != "":
			step.Target, step.Value = "scene", a.Scene
		case a.Global != "":
			step.Target, step.Value = "global."+a.Global, a.Equals
		case a.Signal != "":
			step.Target, step.Value = a.Signal, strconv.Itoa(*a.Count)
		}
	}
	return step
}

func (s UIStep) describe(line int) scenario.Step {
	step := scenario.Step{Line: line, Phase: "UI", Kind: s.Do, Target: s.Name}
	switch s.Do {
	case "wait":
		step.WithinFrames = s.Frames
		fallthrough
	case "assert", "locale", "setting":
		step.Value = s.Want
	case "frame", "ticks":
		step.Value = strconv.Itoa(max(1, s.Frames))
	case "viewport":
		step.Value = fmt.Sprintf("%g × %g", s.X, s.Y)
	}
	return step
}

func inspectUI(file string, raw []byte) scenario.Plan {
	out := scenario.Plan{Version: 1, Line: 1}
	id, err := uiFileID(file)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.ID = id
	fixture, err := parseScenario(raw)
	if err != nil {
		out.Line = fixtureErrorLine(raw, err)
		out.Error = err.Error()
		return out
	}
	lines := stepLines(raw)
	if len(lines) != len(fixture.Steps) {
		out.Error = "ambiguous UI fixture steps"
		return out
	}
	out.Scene, out.Seed = fixture.Scene, strconv.FormatUint(fixture.Seed, 10)
	out.FPS, out.MaxFrames = fixture.FPS, uiTestFrames
	for i, s := range fixture.Steps {
		out.Steps = append(out.Steps, s.describe(lines[i]))
	}
	return out
}

func printPlan(p *project.Project, id string, ui, machine bool, out, stderr io.Writer) int {
	kind, suffix := "scenarios", ".scenario.json"
	if ui {
		kind, suffix = "ui", ".ui.json"
	}
	data, err := readFixture(p, kind, id, suffix)
	summary := scenario.Plan{Version: 1, ID: id, Line: 1}
	if err != nil {
		summary.Error = err.Error()
	} else {
		summary = InspectScenario(p.Module, "tests/"+kind+"/"+id+suffix, data)
	}
	if machine {
		err = json.NewEncoder(out).Encode(summary)
	} else if summary.Error != "" {
		_, err = fmt.Fprintf(stderr, "%s:%d: %s\n", id, summary.Line, summary.Error)
	} else {
		if ui {
			_, err = fmt.Fprintf(out, "%s · seed %s · %d fps\n", id, summary.Seed, summary.FPS)
		} else {
			_, err = fmt.Fprintf(out, "%s · seed %s · %d Hz · render required %t\n", id, summary.Seed, summary.FixedHz, summary.NeedsRender)
		}
		for i, s := range summary.Steps {
			if err != nil {
				break
			}
			if ui {
				_, err = fmt.Fprintf(out, "#%d line %d · UI · %s %s %s\n", i+1, s.Line, s.Kind, s.Target, s.Value)
				continue
			}
			unit, at := "tick", s.Tick
			if s.Frame != 0 {
				unit, at = "frame", s.Frame
			}
			_, err = fmt.Fprintf(out, "#%d line %d · %s %d %s · %s %s %s\n", i+1, s.Line, unit, at, s.Phase, s.Kind, s.Target, s.Value)
		}
	}
	if err != nil || summary.Error != "" {
		return 1
	}
	return 0
}
