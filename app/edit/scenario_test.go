package edit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/run"
)

func TestScenarioWorker(t *testing.T) {
	if status := os.Getenv("AEGO_TEST_SCENARIO_EXIT"); status != "" {
		code, err := strconv.Atoi(status)
		if err != nil {
			t.Fatal(err)
		}
		if code == 42 {
			time.Sleep(15 * time.Second)
		}
		fmt.Print(os.Getenv("AEGO_TEST_SCENARIO_RESULT"))
		os.Exit(code)
	}
	const source = `{"version":1,"project":"scriptreload","id":"pause","fixedHz":60,"seed":"42","maxFrames":10,
"steps":[{"frame":1,"phase":"before","pause":true},
{"frame":3,"phase":"before","pause":false}]}`
	p := orderProject(t, []int{0})
	dir := filepath.Join(p.Root, "tests", "scenarios")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pause.scenario.json"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	success := func() run.TestSuite {
		return run.TestSuite{Version: 1, Passed: 1, Scenarios: []run.ScenarioResult{{
			ID: "pause", Seed: "42", Hash: strings.Repeat("d", 64), Frames: 3, Tick: 1, Step: 2, Line: 3, Phase: "before",
			Steps: []run.StepResult{
				{Step: 1, Line: 2, Frame: 1, TargetFrame: 1, Phase: "before", Kind: "pause", Value: "true"},
				{Step: 2, Line: 3, Frame: 3, TargetFrame: 3, Phase: "before", Kind: "pause", Value: "false"},
			},
		}}}
	}
	fail := run.TestSuite{Version: 1, Failed: 1, Scenarios: []run.ScenarioResult{{ID: "pause", Line: 2, Error: "invalid pause"}}}
	encode := func(s run.TestSuite) string {
		t.Helper()
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	ok := encode(success())
	for _, tc := range []struct {
		name, output string
		code         int
		valid        bool
	}{
		{"complete", ok, 0, true}, {"diagnostic", encode(fail), 1, true},
		{"zero matches", `{"Version":1}`, 0, false}, {"no report", "", 0, false}, {"truncated", ok[:len(ok)-2], 0, false},
		{"crash", ok, 3, false}, {"exit after pass", ok, 1, false}, {"exit after failure", encode(fail), 0, false}, {"timeout", ok, 42, false},
		{"counter only", `{"Version":1,"Passed":1,"Scenarios":[{"ID":"pause"}]}`, 0, false},
		{"success with failure code", strings.Replace(ok, `"ID":"pause"`, `"ID":"pause","Code":"scenario.frame_limit"`, 1), 0, false},
		{"wrong ID", strings.Replace(ok, `"ID":"pause"`, `"ID":"other"`, 1), 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			if tc.code == 42 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 250*time.Millisecond)
				defer cancel()
			}
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestScenarioWorker$")
			tmp := t.TempDir()
			cmd.Env = append(os.Environ(), "TMPDIR="+tmp, "TEMP="+tmp, "TMP="+tmp, "AEGO_TEST_SCENARIO_EXIT="+strconv.Itoa(tc.code), "AEGO_TEST_SCENARIO_RESULT="+tc.output)
			got, err := runRendered(ctx, cmd, p, "pause", run.MovieRange{})
			if tc.valid != (got != nil) || tc.valid != (err == nil) || tc.code == 42 && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(got, err)
			}
			if tc.valid && tc.code == 1 && (got.Scenarios[0].Line != 2 || got.Scenarios[0].Error != "invalid pause") {
				t.Fatal(got)
			}
		})
	}
	for name, change := range map[string]func(*run.ScenarioResult){
		"hash":        func(r *run.ScenarioResult) { r.Hash = "invalid" },
		"seed":        func(r *run.ScenarioResult) { r.Seed = "41" },
		"short":       func(r *run.ScenarioResult) { r.Steps = r.Steps[:1] },
		"order":       func(r *run.ScenarioResult) { r.Steps[0], r.Steps[1] = r.Steps[1], r.Steps[0] },
		"stale":       func(r *run.ScenarioResult) { r.Steps[0].Value = "false" },
		"failed step": func(r *run.ScenarioResult) { r.Steps[1].Failed = true },
		"timing":      func(r *run.ScenarioResult) { r.Steps[0].Frame = 2 },
	} {
		s := success()
		change(&s.Scenarios[0])
		if err := s.ValidateRendered(p, "pause", run.MovieRange{}); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	if err := success().ValidateRendered(p, "pause", run.MovieRange{First: 1, Last: 2}); err == nil {
		t.Error("accepted missing recording")
	}
}

func TestScenarioCapturePublication(t *testing.T) {
	const rel = ".aego/cache/runs/still.png"
	src, dst := t.TempDir(), t.TempDir()
	frame := filepath.Join(src, rel)
	if err := os.MkdirAll(filepath.Dir(frame), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(frame, []byte("frame"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"cancelled", "incomplete", "stale", "current"} {
		t.Run(state, func(t *testing.T) {
			job, cancel := context.WithCancel(t.Context())
			defer cancel()
			report := run.ScenarioResult{Captures: []string{rel}}
			if state == "cancelled" {
				cancel()
			}
			if state == "incomplete" {
				report.Captures = append(report.Captures, ".aego/cache/runs/missing.png")
			}
			var batch scenarioCaptures
			files, err := batch.prepare(job, src, dst, report)
			if (err != nil) != (state == "cancelled" || state == "incomplete") {
				t.Fatal(err)
			}
			if len(files) > 0 {
				if _, err := os.Stat(files[0]); !os.IsNotExist(err) {
					t.Fatal("published before validation", err)
				}
			}
			if err := batch.finish(state == "current"); err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(filepath.Join(dst, ".aego/cache/runs"))
			if err != nil {
				t.Fatal(err)
			}
			if state != "current" {
				if len(entries) != 0 {
					t.Fatal("orphaned files", entries)
				}
				return
			}
			if len(entries) != 1 || len(files) != 1 {
				t.Fatal(entries, files)
			}
			if b, err := os.ReadFile(files[0]); err != nil || string(b) != "frame" {
				t.Fatal(string(b), err)
			}
		})
	}
}
