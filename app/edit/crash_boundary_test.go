package edit

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/diagnostics"
)

type crashProbe struct{ draws int }

func (*crashProbe) ID() string    { return "fault-probe" }
func (*crashProbe) Title() string { return "Panel" }
func (p *crashProbe) Draw(*services.Frame, mathx.Rect) {
	p.draws++
	panic("isolated panel")
}

func TestCrashBoundaries(t *testing.T) {
	const child = "AEGO_TEST_FAULT_PROJECT"
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, mode := range []string{"input", "driver"} {
			for _, kind := range []string{"script", "panel", "worker"} {
				t.Run(lang+"/"+mode+"/"+kind, func(t *testing.T) {
					if root := os.Getenv(child); root != "" {
						runFault(t, root, lang, mode, kind)
						return
					}
					p := platformerAuthoringProject(t)
					ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
					defer cancel()
					cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCrashBoundaries$/^"+lang+"$/^"+mode+"$/^"+kind+"$", "-test.v")
					cmd.Env = append(os.Environ(), child+"="+p.Root, "AEGO_LANG="+lang)
					output, err := cmd.CombinedOutput()
					if ctx.Err() != nil || !bytes.Contains(output, []byte("=== RUN   "+t.Name())) {
						t.Fatalf("child did not complete %v %s", ctx.Err(), output)
					}
					if kind == "worker" {
						if err == nil || !bytes.Contains(output, []byte("panic: isolated job")) {
							t.Fatalf("worker exit %v %s", err, output)
						}
					} else if err != nil || !bytes.Contains(output, []byte("--- PASS: "+t.Name())) {
						t.Fatalf("unexpected exit %v %s", err, output)
					}
					list := diagnostics.CrashReports(p.Root)
					if len(list) != 1 {
						t.Fatalf("expected one report, got %+v %s", list, output)
					}
					r := list[0]
					if kind == "script" {
						if r.Kind != "script" || len(r.Frames) == 0 {
							t.Fatal(r)
						}
					} else {
						where, symbol := "worker", "runFault"
						if kind == "panel" {
							where, symbol = "panel fault-probe", "crashProbe"
						}
						stack, err := r.LocalSection(p.Root, "go.stack")
						if r.Kind != "panic" || r.Where != where || err != nil || !bytes.Contains(stack, []byte(symbol)) {
							t.Fatal(r, err, string(stack))
						}
					}
				})
			}
		}
	}
}

func runFault(t *testing.T, root, lang, mode, kind string) {
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	p.Native = false
	if kind == "script" {
		addFault(t, p.Root)
	}
	s, err := Open(p, headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	if i18n.Default().Language() != lang {
		t.Fatal("language")
	}
	pc := s.App.Play()
	if mode == "input" {
		codeTestInput(s).key(input.KeyP, input.PrimaryMod())
	} else if err := pc.StartProject(); err != nil {
		t.Fatal(err)
	}
	if pc.World() == nil {
		t.Fatal("Play did not start")
	}
	switch kind {
	case "script":
		for range 5 {
			pc.Tick(1.0 / 60)
		}
		checkScriptFault(t, s)
	case "panel":
		w := s.App.Workspace()
		probe := new(crashProbe)
		if err := w.Register(workspace.Desc{Panel: probe, Near: workspace.Console}); err != nil {
			t.Fatal(err)
		}
		w.Focus(probe.ID())
		for range 5 {
			s.Step()
		}
		if probe.draws != 1 || pc.Frames() < 2 {
			t.Fatal("panel boundary", probe.draws, pc.Frames())
		}
	case "worker":
		s.Engine.Jobs().Submit(func() { panic("isolated job") })
		time.Sleep(10 * time.Second)
		t.Fatal("worker never terminated")
	}
}
