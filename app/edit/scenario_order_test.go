package edit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/edit/internal/playcopy"
	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/project"
)

const orderFile = "scripts/demo/order_test.aes"

// Independent vectors for seed 73, variant order, package scriptreload/demo, and the first two draws.
var orderCases = []struct {
	name          string
	seed          uint64
	first, second int
}{
	{"TestAlpha", 1610323454180544923, 92802241, 8195162},
	{"TestBeta", 11045370743192915694, 99403560, 21490110},
	{"TestGamma", 10688320866533625420, 52211176, 23562762},
	{"TestDelta", 9002631477828526645, 97002427, 41353179},
}

func orderProject(t *testing.T, order []int) *project.Project {
	t.Helper()
	root := t.TempDir()
	base := projects.ExampleDir(filepath.Join("..", ".."), "scriptreload")
	game, err := os.ReadFile(filepath.Join(base, project.FileName))
	if err != nil {
		t.Fatal(err)
	}
	var file strings.Builder
	file.WriteString("package demo\nimport (\n \"aego/rand\"\n \"aego/testing\"\n)\n")
	for _, idx := range order {
		c := orderCases[idx]
		fmt.Fprintf(&file, "func %s() {\n testing.Equal(rand.Int(1,99999999),%d)\n testing.Equal(rand.Int(1,99999999),%d)\n}\n", c.name, c.first, c.second)
	}
	if err := playcopy.Write(base, root, map[string][]byte{project.FileName: game, orderFile: []byte(file.String())}, true); err != nil {
		t.Fatal(err)
	}
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func runOrder(t *testing.T, driver string, order []int, single bool) {
	t.Helper()
	p := orderProject(t, order)
	req := context.TestRequest{File: orderFile, Seed: 73, Variant: "order"}
	args := []string{"test", "--file", req.File, "--json", "--seed", "73", "--variant", req.Variant}
	if single {
		req.Case = "scriptreload/demo." + orderCases[order[0]].name
		args = append(args, "--case", req.Case)
		order = order[:1]
	}
	check := func(i int, name, seed string) {
		t.Helper()
		c := orderCases[order[i]]
		if name != "scriptreload/demo."+c.name || seed != strconv.FormatUint(c.seed, 10) {
			t.Fatal(i, name, seed, c)
		}
	}
	if driver == "cli" {
		var out, diag bytes.Buffer
		code := run.Tool(p, args, &out, &diag)
		var suite run.TestSuite
		if err := json.Unmarshal(out.Bytes(), &suite); err != nil || code != 0 || suite.Failed != 0 || suite.Passed != len(order) || suite.Scripts == nil || len(suite.Scripts.Results) != len(order) {
			t.Fatal(code, err, diag.String(), out.String())
		}
		for i, item := range suite.Scripts.Results {
			if item.Fault != nil {
				t.Fatal(item.Fault)
			}
			check(i, item.Package+"."+item.Name, strconv.FormatUint(item.Seed, 10))
		}
		return
	}
	s, err := Open(p, headless())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	result := waitTestRun(t, s, req)
	if result.Stale || result.Cancelled || result.Error != "" || len(result.Cases) != len(order) || result.Request != req {
		t.Fatalf("%+v", result)
	}
	for i, item := range result.Cases {
		if item.Failure != "" {
			t.Fatal(item)
		}
		check(i, item.Name, item.Seed)
	}
}

func TestScenarioSelection(t *testing.T) {
	p := orderProject(t, []int{0, 1})
	s, err := Open(p, headless())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	for _, tc := range []struct {
		name string
		req  context.TestRequest
	}{
		{"empty", context.TestRequest{File: orderFile, Case: "scriptreload/demo.TestMissing", Seed: 73}},
		{"invalid", context.TestRequest{File: "tests/scenarios/missing.scenario.json", Seed: 73}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := waitTestRun(t, s, tc.req)
			if got.Request != tc.req || got.Stale || got.Cancelled {
				t.Fatal(got)
			}
			switch tc.name {
			case "empty":
				if len(got.Cases) != 0 || !strings.Contains(got.Error, "no tests matched") {
					t.Fatal(got)
				}
			case "invalid":
				if len(got.Cases) != 1 || got.Cases[0].Target != tc.req.File || got.Cases[0].Failure == "" {
					t.Fatal(got)
				}
			}
		})
	}
}

func TestScenarioCaseOrder(t *testing.T) {
	for _, driver := range []string{"cli", "editor"} {
		t.Run(driver, func(t *testing.T) {
			for _, r := range []struct {
				name  string
				order []int
			}{
				{"normal", []int{0, 1, 2, 3}},
				{"reversed", []int{3, 2, 1, 0}},
				{"shuffled", []int{1, 3, 0, 2}},
			} {
				t.Run(r.name, func(t *testing.T) { runOrder(t, driver, r.order, false) })
			}
			for _, mode := range []string{"separate", "parallel"} {
				t.Run(mode, func(t *testing.T) {
					for i, c := range orderCases {
						t.Run(c.name, func(t *testing.T) {
							if mode == "parallel" {
								t.Parallel()
							}
							runOrder(t, driver, []int{i, (i + 1) % 4}, true)
						})
					}
				})
			}
		})
	}
}

func waitTestRun(t *testing.T, s *Session, req context.TestRequest) *context.TestRun {
	t.Helper()
	var result *context.TestRun
	s.runTests(req, func(r context.TestRun) { result = &r })
	deadline := time.Now().Add(15 * time.Second)
	for result == nil && time.Now().Before(deadline) {
		s.Step()
		time.Sleep(time.Millisecond)
	}

	if result == nil {
		t.Fatal("editor did not deliver the test result")
	}
	return result
}
