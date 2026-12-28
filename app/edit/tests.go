package edit

import (
	"bytes"
	stdctx "context"
	"crypto/sha256"
	"fmt"
	"os"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/app/edit/internal/playcopy"
	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/diagnostics/summary"
	"go.akarpov.ru/aego/project/scenario"
	"go.akarpov.ru/aego/script/harness"
)

func (s *Session) inspectScenario(file string, raw []byte) scenario.Plan {
	return run.InspectScenario(s.Project.Module, file, raw)
}

func (s *Session) runTests(req context.TestRequest, done func(context.TestRun)) {
	p, mods := s.Project.Clone(), s.mods
	docs := s.App.Context().Docs
	overlays := map[string][]byte{}
	snapshots := map[string][32]byte{}
	for _, doc := range docs.Scripts() {
		if doc.ReadOnly || (!strings.HasSuffix(doc.Path, ".aes") && !context.IsTestFixture(doc.Path)) {
			continue
		}
		b := bytes.Clone(doc.Code.Bytes())
		if !context.IsTestFixture(doc.Path) {
			overlays[doc.Path] = b
		}
		snapshots[doc.Path] = sha256.Sum256(b)
	}
	var inputs map[string][]byte
	if context.IsTestFixture(req.File) || req.File == "" && req.Case == "" {
		inputs = playcopy.Overlay(docs, p, true)
	}
	job, cancel := stdctx.WithCancel(stdctx.Background())
	s.cancelTests = cancel
	jobs := s.Engine.Jobs()
	var buf bytes.Buffer
	var report *summary.Scenario
	var tape []byte
	result := context.TestRun{Request: req}
	var captures scenarioCaptures
	finish := func() {
		result.Output = buf.String()
		jobs.OnMain(func() {
			defer cancel()
			s.cancelTests = nil
			if job.Err() != nil || s.closing {
				_ = captures.finish(false)
				if !s.closing {
					done(context.TestRun{Request: req, Cancelled: true})
				}
				return
			}
			for _, doc := range docs.Scripts() {
				if doc.ReadOnly || (!strings.HasSuffix(doc.Path, ".aes") && !context.IsTestFixture(doc.Path)) {
					continue
				}
				if hash, ok := snapshots[doc.Path]; ok {
					delete(snapshots, doc.Path)
					if sha256.Sum256(doc.Code.Bytes()) != hash {
						result.Stale = true
					}
				} else if doc.Dirty() {
					result.Stale = true
				}
			}
			result.Stale = result.Stale || len(snapshots) > 0 || s.Project.Revision() != p.Revision() || !s.App.TestInputsCurrent()
			if err := captures.finish(!result.Stale && result.Error == ""); err != nil {
				result.Error = err.Error()
			}
			if result.Stale || result.Error != "" {
				for i := range result.Cases {
					result.Cases[i].Artifacts = nil
					result.Cases[i].Movie = nil
				}
			}
			done(result)
		})
	}

	execute := func(target *project.Project, yield func() bool) {
		var suite *run.TestSuite
		var err error
		if req.Debug {
			suite, err = run.DebugScenario(target, req.File, report, tape, s.Scripts.Debugger(), yield, mods...)
		} else if req.Render {
			if target == p || req.Profile || !context.IsScenario(req.File) {
				result.Error = "expected an isolated scenario file"
				return
			}
			suite, err = renderScenario(job, target, req)
		} else if req.Profile {
			suite, result.Calls, err = run.ProfileScenario(target, req.File, mods...)
		} else {
			suite, err = run.RunTests(target, overlays, harness.Options{Seed: req.Seed, Variant: req.Variant, File: req.File, Case: req.Case}, &buf, mods...)
		}
		if suite != nil {
			for _, item := range suite.Diagnostics {
				result.Diagnostics = append(result.Diagnostics, context.ScriptProblem{Category: "tests", Path: item.File, Line: item.Line, Col: item.Column, Code: item.Code, Message: item.Message, Error: item.Severity == "error"})
			}
		}
		if err != nil {
			result.Error = err.Error()
			return
		}
		if suite.Scripts != nil {
			for _, test := range suite.Scripts.Results {
				item := context.TestCase{Seed: strconv.FormatUint(test.Seed, 10), Name: test.Package + "." + test.Name, File: test.File, Line: test.Line, Target: test.File, TargetLine: test.Line}
				if f := test.Fault; f != nil {
					item.Failure = f.Error()
					item.Code = f.Code
					if len(f.Stack) > 0 {
						item.Target = f.Stack[0].File
						item.TargetLine = f.Stack[0].Line
						for _, frame := range f.Stack[:min(64, len(f.Stack))] {
							item.Stack = append(item.Stack, context.TestFrame{Function: frame.Function, File: frame.File, Line: frame.Line, Column: frame.Column})
						}
					}
				}
				result.Cases = append(result.Cases, item)
			}
		}
		for _, test := range suite.Scenarios {
			file := "tests/scenarios/" + test.ID + ".scenario.json"
			item := context.TestCase{Name: test.ID, Failure: test.Error, File: file, Line: 1, Target: file, TargetLine: max(1, test.Line), Code: "scenario", Seed: test.Seed}
			if test.Code != "" {
				item.Code = test.Code
			}
			if review := test.Review(); review != nil {
				root := p.Root
				item.Report = &context.TestReport{Preview: review.Text, Bytes: review.Archive.Size(), Save: func() (string, error) { return review.Archive.Save(root) }}
			}
			if req.Render {
				if m := test.Movie; m != nil {
					item.Movie = &context.TestMovie{Width: m.Width, Height: m.Height, FPS: m.FPS, Frames: m.Frames, Samples: m.Samples, Rate: m.Rate, Dropped: m.Dropped, Codec: m.Codec}
				}
				item.Artifacts, err = captures.prepare(job, target.Root, p.Root, test)
				if err != nil {
					result.Error = err.Error()
					return
				}
			}
			item.Steps = testSteps(test.Steps)
			result.Cases = append(result.Cases, item)
		}
		for _, test := range suite.UI {
			file := "tests/ui/" + test.File
			result.Cases = append(result.Cases, context.TestCase{Name: test.File, Failure: test.Error,
				File: file, Line: 1, Target: file, TargetLine: test.Line, Seed: strconv.FormatUint(test.Seed, 10),
				Steps: testSteps(test.Results)})
		}

	}
	jobs.Submit(func() {
		var tmp string
		var handedOff bool
		cleanup := func() {
			if tmp != "" {
				os.RemoveAll(tmp)
			}
			finish()
		}
		defer func() {
			if handedOff {
				return
			}
			if v := recover(); v != nil {
				result.Error = fmt.Sprintf("script test runner: %v", v)
			}
			cleanup()
		}()
		if req.Recording != (scenario.RecordingRef{}) {
			if !req.Debug {
				result.Error = "expected a recording debug request"
				return
			}
			saved, data, err := summary.ReadRecording(p.Root, engine.Version, req.Recording)
			if err != nil {
				result.Error = err.Error()
				return
			}
			report, tape = &saved, data
		}
		if job.Err() != nil {
			return
		}
		target := p
		if inputs != nil {
			var err error
			tmp, err = os.MkdirTemp("", "aego-tests-")
			if err != nil {
				result.Error = err.Error()
				return
			}

			if err = playcopy.WriteContext(job, p.Root, tmp, inputs, true); err != nil {
				result.Error = err.Error()
				return
			}
			if target, err = project.Load(tmp); err != nil {
				result.Error = err.Error()
				return
			}
		}

		if job.Err() != nil {
			return
		}
		if req.Debug {
			if target == p || req.Render || req.Profile {
				result.Error = "expected an isolated debug scenario"
				return
			}
			handedOff = true
			jobs.OnMain(func() {
				if s.closing || job.Err() != nil || s.Scripts.last != nil {
					result.Error = "debugger unavailable"
					cleanup()
					return
				}
				s.startDebugTest(job, func(yield func() bool) {
					defer cleanup()
					defer func() {
						if v := recover(); v != nil {
							result.Error = fmt.Sprintf("debug scenario: %v", v)
						}
					}()
					execute(target, yield)
				})
			})
			return
		}
		execute(target, nil)
	})
}

func testSteps(steps []run.StepResult) []context.TestStep {
	out := make([]context.TestStep, len(steps))
	for i, s := range steps {
		out[i] = context.TestStep{
			Step: s.Step, Line: s.Line, Target: s.Target, Value: s.Value, TargetTick: s.TargetTick, TargetFrame: s.TargetFrame,
			Frame: s.Frame, Tick: s.Tick, Kind: s.Kind, Phase: s.Phase,
			Expected: s.Expected, Actual: s.Actual, Failed: s.Failed, LastEvent: s.LastEvent,
		}
	}
	return out
}
