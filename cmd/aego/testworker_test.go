package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/run"
)

func TestScenarioNativeWorker(t *testing.T) {
	if i := slices.Index(os.Args, "--"); i > 0 && len(os.Args) > i+1 && os.Getenv("AEGO_TEST_NATIVE_WORKER") == "1" {
		switch os.Args[i+1] {
		case "crash":
			os.Exit(3)
		case "timeout":
			time.Sleep(30 * time.Second)
		case "absent-worker":
			os.Exit(0)
		case "cut":
			fmt.Print(`{"Version":1,"Code":0,"Output":"AAAA`)
			os.Exit(0)
		case "inconsistent":
			fmt.Print(`{"Version":1,"Code":1,"Output":"AAAA"}`)
			os.Exit(0)
		default:
			os.Args = append([]string{os.Args[0], "--tool", "test-worker"}, os.Args[i+1:]...)
			run.Main()
		}
		t.Fatal("worker unexpectedly returned")
	}
	root := copyProject(t, "scriptreload")
	for _, tc := range []struct {
		name string
		args []string
		want int
	}{
		{"text", []string{"--scenario", "single-reward"}, 0},
		{"json", []string{"--scenario", "single-reward", "--json"}, 0},
		{"plan", []string{"--scenario", "single-reward", "--plan", "--json"}, 0},
		{"empty", []string{"--run", "no-such-case", "--json"}, 1},
		{"invalid", []string{"--scenario", "no-such-file", "--json"}, 1},
		{"empty-case", []string{"--case", ""}, 2},
		{"empty-file", []string{"--file", ""}, 2},
		{"empty-filter", []string{"--run", ""}, 2},
		{"crash", nil, -1}, {"timeout", nil, -1}, {"absent-worker", nil, -1}, {"cut", nil, -1}, {"inconsistent", nil, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			if tc.name == "timeout" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 250*time.Millisecond)
				defer cancel()
			}
			args := tc.args
			if args == nil {
				args = []string{tc.name}
			}
			cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestScenarioNativeWorker$", "--"}, args...)...)
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "AEGO_TEST_NATIVE_WORKER=1")
			var out, diag bytes.Buffer
			status, err := collectTests(ctx, cmd, &out, &diag)
			if tc.want == -1 {
				if status == 0 || err == nil || out.Len() != 0 || tc.name == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatal(status, err, out.String())
				}
				return
			}
			if status != tc.want || err != nil {
				t.Fatal(status, err, out.String(), diag.String())
			}
			switch tc.name {
			case "json", "invalid", "empty":
				var suite run.TestSuite
				if json.Unmarshal(out.Bytes(), &suite) != nil || suite.Version != 1 || status == 0 && (suite.Passed != 1 || len(suite.Scenarios) != 1 || suite.Scenarios[0].Tick != 60) || status == 1 && (suite.Passed != 0 || suite.Failed == 0 && suite.Error == "") {
					t.Fatal(out.String())
				}
			case "text":
				if !strings.Contains(out.String(), "PASS single-reward") {
					t.Fatal(out.String())
				}
			case "plan":
				if !json.Valid(out.Bytes()) || !strings.Contains(out.String(), `"Seed":"73"`) {
					t.Fatal(out.String())
				}
			default:
				if diag.Len() == 0 {
					t.Fatal("missing selection error")
				}
			}
		})
	}
}
