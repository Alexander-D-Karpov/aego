package run

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/scenario"
)

// ValidateRendered checks a single child report against the same isolated sources that the child ran.
func (s TestSuite) ValidateRendered(p *project.Project, id string, movie MovieRange) error {
	if s.Version != 1 || s.Error != "" || s.Scripts != nil || len(s.UI) != 0 || len(s.Scenarios) != 1 || s.Scenarios[0].ID != id {
		return errors.New("expected one rendered scenario for " + id)
	}
	r := s.Scenarios[0]
	if r.Code != "" && (r.Error == "" || r.Code != scenario.WaitTimeout && r.Code != scenario.FrameLimit) {
		return errors.New("invalid rendered scenario diagnostic")
	}
	if s.Failed == 1 && s.Passed == 0 && strings.TrimSpace(r.Error) != "" {
		return nil // A parse or initialization error can precede the first step.
	}
	if s.Failed != 0 || s.Passed != 1 || r.Error != "" {
		return errors.New("invalid rendered scenario outcome")
	}
	raw, err := readFixture(p, "scenarios", id, ".scenario.json")
	if err != nil {
		return err
	}
	plan, err := parsePlan(raw, &ScenarioResult{})
	if err != nil {
		return err
	}
	if _, err := plan.identity(p.Module, id); err != nil {
		return err
	}
	if movie != (MovieRange{}) {
		plan.Movie = &movie
		if err := plan.validateMovie(); err != nil {
			return err
		}
	}
	return plan.checkCompletion(r)
}

func (plan Scenario) checkCompletion(r ScenarioResult) error {
	if r.Seed != plan.Seed || r.Step != len(plan.Steps) || len(r.Steps) != len(plan.Steps) || r.Frames < 1 || r.Frames > plan.MaxFrames || r.Tick > uint64(r.Frames) {
		return errors.New("incomplete rendered scenario result")
	}
	if _, err := hex.DecodeString(r.Hash); len(r.Hash) != 64 || err != nil || r.Hash != strings.ToLower(r.Hash) {
		return errors.New("invalid final scenario hash")
	}
	captures, goldens, marks := 0, 0, 0
	var previous StepResult
	for i, step := range plan.Steps {
		got := r.Steps[i]
		want := step.describe(plan.lines[i])
		if got.Failed || got.Step != i+1 || got.Line != want.Line || got.Phase != want.Phase || got.Kind != want.Kind ||
			got.Target != want.Target || got.Value != want.Value || got.TargetTick != step.Tick || got.TargetFrame != step.Frame {
			return fmt.Errorf("unexpected rendered step %d at line %d", i+1, want.Line)
		}
		if got.Frame < max(1, previous.Frame, step.Frame) || got.Frame > r.Frames || got.Tick < previous.Tick || got.Tick > r.Tick || got.Tick > uint64(got.Frame) ||
			step.Frame > 0 && got.Frame > step.Frame+want.WithinFrames ||
			step.Tick > 0 && (step.Phase == "after" && got.Tick != uint64(step.Tick) || step.Phase == "before" && got.Tick+1 != uint64(step.Tick)) {
			return fmt.Errorf("invalid timing for rendered step %d", i+1)
		}
		if step.Capture != "" {
			captures++
		}
		if step.Golden != nil {
			goldens++
		}
		if step.Mark != "" {
			if marks >= len(r.Marks) || r.Marks[marks] != (ScenarioMark{step.Mark, got.Frame, got.Tick}) {
				return fmt.Errorf("invalid rendered mark %q", step.Mark)
			}
			marks++
		}
		previous = got
	}
	if previous.Line != r.Line || previous.Phase != r.Phase || len(r.Captures) != captures || len(r.Goldens) != goldens || len(r.Marks) != marks {
		return errors.New("missing or inconsistent final step or rendered artifacts")
	}
	return r.checkMovie(plan.Movie)
}

func (r ScenarioResult) checkMovie(span *MovieRange) error {
	m := r.Movie
	if span == nil || span.BeforeFailure > 0 {
		if m != nil {
			return errors.New("unexpected recording on success")
		}
		return nil
	}
	first, last, reason := span.First, span.Last, "range"
	if span.After != "" {
		reason = "after:" + span.After
		for _, mark := range r.Marks {
			if mark.Name == span.After {
				first, last = mark.Frame+1, mark.Frame+span.Frames
				break
			}
		}
	}
	if m == nil || m.Path == "" || m.First != first || m.Last != last || m.Last > r.Frames || m.Frames != last-first+1 || m.Dropped != 0 || m.FPS != 60 || m.Reason != reason {
		return errors.New("missing or incomplete scenario recording")
	}
	if span.Audio && (m.Rate <= 0 || m.Channels != 2 || m.Samples != int(int64(last)*int64(m.Rate)/60-int64(first-1)*int64(m.Rate)/60)) ||
		!span.Audio && (m.Samples != 0 || m.Channels != 0) {
		return errors.New("inconsistent scenario recording audio")
	}
	return nil
}
