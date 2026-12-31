package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.akarpov.ru/aego/project"
)

const maxScenarioFrames = 36000

var scenarioID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,95}$`)

type ScenarioInput struct {
	File, Project, SHA256 string
}
type Scenario struct {
	Input              *ScenarioInput
	Version            int
	ID, Project        string
	Scene              string
	Seed               string
	Modules            []string
	FixedHz, MaxFrames int
	Steps              []ScenarioStep
	Movie              *MovieRange
	lines              []int
	accept             string
}

type ScenarioStep struct {
	Tick, Frame int
	Phase       string
	Action      string
	Player      int
	Down        *bool
	Pause       *bool
	Assert      *Expectation
	UI          *UIStep
	Mark        string
	Capture     string
	Golden      *GoldenRule
}

type Expectation struct {
	Script, Signal, Scene, Model, Global string
	Equals                               string
	Count                                *int
	WithinFrames                         int
}

// StepResult describes one completed or failed operation, after any bounded retries.
type StepResult struct {
	Target, Value     string `json:",omitempty"`
	TargetTick        int    `json:",omitempty"`
	TargetFrame       int    `json:",omitempty"`
	LastEvent         string `json:",omitempty"`
	Step, Line, Frame int
	Tick              uint64 `json:",string"`
	Phase, Kind       string
	Expected, Actual  string `json:",omitempty"`
	Failed            bool   `json:",omitempty"`
}

type ScenarioResult struct {
	review                      *ScenarioReview
	Movie                       *MovieResult   `json:",omitempty"`
	Steps                       []StepResult   `json:",omitempty"`
	Goldens                     []GoldenResult `json:",omitempty"`
	ID                          string
	Code                        string `json:",omitempty"`
	Seed                        string
	Frames, Step                int
	Line                        int
	Tick                        uint64 `json:",string"`
	Phase                       string
	Expected, Actual, LastEvent string         `json:",omitempty"`
	Marks                       []ScenarioMark `json:",omitempty"`
	Captures                    []string       `json:",omitempty"`
	Error                       string         `json:",omitempty"`
	Hash                        string         `json:",omitempty"`
}

type ScenarioMark struct {
	Name  string
	Frame int
	Tick  uint64 `json:",string"`
}

func readFixture(p *project.Project, kind, name, suffix string) ([]byte, error) {
	if name == "" || !filepath.IsLocal(name) || filepath.Base(name) != name || len(name) > 160 || strings.ContainsAny(name, "/\\") {
		return nil, fmt.Errorf("expected %s fixture name", kind)
	}
	root, err := os.OpenRoot(p.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	path := filepath.Join("tests", kind, name+suffix)
	if st, err := root.Stat(path); err != nil {
		return nil, err
	} else if !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return nil, fmt.Errorf("expected regular fixture file up to 1 MiB")
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, (1<<20)+1))
}

func fixtureScene(p *project.Project, name string) (string, error) {
	if name == "" {
		return "", nil
	}
	if !filepath.IsLocal(name) || filepath.Ext(name) != ".aescene" {
		return "", errors.New("invalid test scene path")
	}
	path, err := filepath.EvalSymlinks(filepath.Join(p.Root, name))
	if err != nil {
		return "", err
	}
	base, err := filepath.EvalSymlinks(p.Root)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("scene must be inside the project")
	}
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		return "", errors.New("test scene must be a regular file")
	}
	// The asset index uses paths relative to the project's original spelling.
	return filepath.Join(p.Root, rel), nil
}

// Keep the editor location tied to the exact JSON bytes used by the runner.
func stepLines(raw []byte) []int {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return nil
	}
	var lines []int
	var skip json.RawMessage
	line, start := 1, 0
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil
		}
		if !strings.EqualFold(fmt.Sprint(key), "steps") {
			if dec.Decode(&skip) != nil {
				return nil
			}
			continue
		}
		if _, err := dec.Token(); err != nil {
			return nil
		}
		for dec.More() {
			if dec.Decode(&skip) != nil || len(lines) >= 2048 {
				return nil
			}
			at := int(dec.InputOffset()) - len(skip)
			line += bytes.Count(raw[start:at], []byte{'\n'})
			lines = append(lines, line)
			start = at
		}
		if _, err := dec.Token(); err != nil {
			return nil
		}
	}
	return lines
}

func fixtureErrorLine(raw []byte, err error) int {
	var offset int64
	if syntax, ok := errors.AsType[*json.SyntaxError](err); ok {
		offset = syntax.Offset
	} else if mismatch, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		offset = mismatch.Offset
	}
	return 1 + bytes.Count(raw[:min(int64(len(raw)), max(0, offset-1))], []byte{'\n'})
}

func parsePlan(raw []byte, r *ScenarioResult) (Scenario, error) {
	var plan Scenario
	if len(raw) > 1<<20 {
		return plan, errors.New("scenario exceeds 1 MiB")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&plan); err != nil {
		r.Line = fixtureErrorLine(raw, err)
		return plan, err
	}
	if dec.Decode(new(any)) != io.EOF || plan.Version != 1 || !scenarioID.MatchString(plan.ID) || plan.Project == "" || plan.FixedHz < 1 || plan.FixedHz > 240 || plan.MaxFrames < 1 || plan.MaxFrames > maxScenarioFrames || len(plan.Steps) == 0 || len(plan.Steps) > 2048 {
		return plan, errors.New("expected one v1 scenario, project, ID, fixedHz, maxFrames and 1…2048 steps")
	}
	if err := plan.validateMovie(); err != nil {
		return plan, err
	}
	plan.lines = stepLines(raw)
	if len(plan.lines) != len(plan.Steps) {
		return plan, errors.New("invalid or repeated steps array")
	}
	markers := map[string]bool{}
	var previous [2]int
	captures := 0
	for i, s := range plan.Steps {
		r.Step, r.Line, r.Phase = i+1, plan.lines[i], s.Phase
		if plan.Input != nil && s.Action != "" {
			return plan, errors.New("recorded input and manual actions cannot be combined")
		}
		if err := s.validate(plan.MaxFrames); err != nil {
			return plan, fmt.Errorf("step %d: %w", i+1, err)
		}
		domain, instant := 0, s.Tick
		if s.Frame > 0 {
			domain, instant = 1, s.Frame
		}
		instant *= 2
		if s.Phase == "after" {
			instant++
		}
		if instant < previous[domain] {
			return plan, fmt.Errorf("step %d: time or phase moves backwards", i+1)
		}
		previous[domain] = instant
		if s.Capture != "" {
			captures++
		}
		for _, id := range []string{s.Mark, s.Capture} {
			if id == "" {
				continue
			}
			if !scenarioID.MatchString(id) || markers[id] {
				return plan, fmt.Errorf("step %d: invalid or duplicate marker", i+1)
			}
			markers[id] = true
		}
	}
	r.Step, r.Line, r.Phase = 0, 1, ""
	if captures > maxShots {
		return plan, fmt.Errorf("too many captures (max %d)", maxShots)
	}
	return plan, nil
}

func exactlyOne(conditions ...bool) bool {
	n := 0
	for _, ok := range conditions {
		if ok {
			n++
		}
	}
	return n == 1
}

func (s ScenarioStep) validate(budget int) error {
	if s.Phase != "before" && s.Phase != "after" || s.Tick < 0 || s.Frame < 0 || s.Frame > budget || s.Tick > budget || !exactlyOne(s.Tick > 0, s.Frame > 0) {
		return errors.New("choose one positive tick or frame and a before/after phase")
	}
	if !exactlyOne(s.Action != "", s.Pause != nil, s.Assert != nil, s.UI != nil, s.Mark != "", s.Capture != "") {
		return errors.New("expected a single action, assertion, UI operation, pause, mark or capture")
	}
	if s.Action != "" {
		if s.Player < 1 || s.Down == nil || s.Phase != "before" {
			return errors.New("input requires phase before, one-based player and down")
		}
	} else if s.Player != 0 || s.Down != nil {
		return errors.New("player and down require an action")
	}
	if s.Pause != nil && (s.Frame == 0 || s.Phase != "before") {
		return errors.New("pause changes require a frame before simulation")
	}
	if s.Golden != nil && s.Capture == "" {
		return errors.New("golden requires a named capture")
	}
	if s.Capture != "" && (s.Frame == 0 || s.Phase != "after") {
		return errors.New("capture requires a completed frame")
	}
	if s.UI != nil && (s.UI.Do != "assert" || s.Phase != "after") {
		return errors.New("UI assertions require phase after")
	}
	if a := s.Assert; a != nil {
		if !exactlyOne(a.Script != "", a.Signal != "", a.Model != "", a.Scene != "", a.Global != "") || a.WithinFrames < 0 || a.WithinFrames > budget || a.WithinFrames > 0 && (s.Frame == 0 || s.Phase != "after") {
			return errors.New("invalid observation or wait bound")
		}
		if (a.Count != nil) != (a.Signal != "") || a.Count != nil && *a.Count < 0 || (a.Script != "" || a.Global != "") != (a.Equals != "") {
			return errors.New("signal requires count, script or global requires equals")
		}
		if a.Script != "" && strings.Count(a.Script, ".") < 2 {
			return errors.New("expected Node.Script.field")
		}
		if a.Model != "" {
			cs, err := parseChecks([]string{a.Model})
			if err != nil || len(cs) != 1 || cs[0].frame >= 0 {
				return errors.New("invalid scene assertion")
			}
		}
	}
	return nil
}
