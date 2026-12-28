package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/diagnostics/summary"
	"go.akarpov.ru/aego/sdk"
)

func (plan Scenario) readRecording(p *project.Project, replay []byte) ([]byte, error) {
	tape := plan.Input
	if !scenarioID.MatchString(tape.File) || tape.Project == "" {
		return nil, errors.New("expected recording ID and recording project")
	}
	data, err := readFixture(p, "scenarios", tape.File, ".aeinput")
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != tape.SHA256 || replay != nil && !bytes.Equal(data, replay) {
		return nil, errors.New("scenario input hash mismatch")
	}
	r, err := input.DecodeRecording(data)
	if err != nil {
		return nil, err
	}
	m := r.Meta()
	if m.Project != tape.Project || strconv.FormatUint(m.Seed, 10) != plan.Seed || m.FixedHz != float64(plan.FixedHz) {
		return nil, errors.New("scenario recording identity, seed or tick rate mismatch")
	}
	return data, nil
}

type ScenarioReview struct {
	Archive summary.Archive
	Text    string
}

func (r *ScenarioResult) Review() *ScenarioReview { return r.review }

func reviewScenario(raw, recording []byte, r ScenarioResult, failed bool) *ScenarioReview {
	if len(recording) > 64<<10 {
		return nil
	}
	decoded, err := input.DecodeRecording(recording)
	if err != nil || !bytes.Equal(recording, decoded.Encode()) {
		return nil
	}
	a, err := summary.ReviewScenario(summary.Scenario{Engine: engine.Version, ID: r.ID, Fixture: fmt.Sprintf("%x", sha256.Sum256(raw)), Recording: fmt.Sprintf("%x", sha256.Sum256(recording)), Step: r.Step, Frame: r.Frames, Tick: r.Tick, Failed: failed}, recording)
	if err != nil {
		return nil
	}
	var text strings.Builder
	fmt.Fprintf(&text, "scenario.json\n%s\n\nrecording.aeinput (%d B)\n", a.Text(), len(recording))
	for line := range strings.Lines(string(recording)) {
		if len(line) > 2 && line[1] == ' ' && strings.ContainsRune("clj", rune(line[0])) {
			token := line[2:]
			data, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(token))
			if err != nil {
				return nil
			}
			fmt.Fprintf(&text, "%c %s\n", line[0], data)
		} else {
			text.WriteString(line)
		}
	}
	return &ScenarioReview{a, text.String()}
}

func reproduce(p *project.Project, path string, mods []sdk.Module) (*TestSuite, error) {
	report, tape, err := summary.ReadScenario(path, engine.Version)
	if err != nil {
		return nil, err
	}
	if !scenarioID.MatchString(report.ID) {
		return nil, errors.New("expected a local scenario ID")
	}
	s := &TestSuite{Version: 1}
	s.addScenario(playScenario(p, report.ID, maxScenarioFrames, scenarioOptions{replay: &report, recording: tape}, mods...))
	return s, nil
}
