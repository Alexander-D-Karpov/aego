package modulecheck

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app"
	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/tests/modulecheck/fakephys"
)

type matrixFrame struct{}

func (matrixFrame) Init(*engine.Engine) error { return nil }
func (matrixFrame) Event(platform.Event)      {}
func (matrixFrame) FixedUpdate(float64)       {}
func (matrixFrame) Update(float64)            {}
func (matrixFrame) Render(float64)            {}
func (matrixFrame) Shutdown()                 {}

func minimumCatalog(t *testing.T, all assembly.Catalog, ids ...string) assembly.Catalog {
	t.Helper()
	var out assembly.Catalog
	required := map[string]bool{}
	var add func(string)
	add = func(id string) {
		if required[id] {
			return
		}
		required[id] = true
		for _, entry := range all {
			if entry.ID != id {
				continue
			}
			for _, dep := range entry.Requires {
				add(dep)
			}
			return
		}
		t.Fatalf("no catalog entry for %s", id)
	}
	add(base.CoreID)
	for _, id := range ids {
		add(id)
	}
	for _, e := range all {
		if required[e.ID] {
			out = append(out, e)
		}
	}
	return out
}

func buildCatalog(t *testing.T, c assembly.Catalog, cfg engine.Config, extra ...module.Module) {
	t.Helper()
	runCatalog(t, c, cfg, nil, extra...)
}

func runCatalog(t *testing.T, c assembly.Catalog, cfg engine.Config, probe *scriptProbe, extra ...module.Module) {
	t.Helper()
	if !cfg.Headless {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
	}
	p, err := project.Create(t.TempDir(), "Check", false)
	if err != nil {
		t.Fatal(err)
	}
	config := app.Config{Engine: cfg, Logger: log.Nop(), Catalog: c, NoProfile: true, FailOnScriptErrors: true, NoExternalImportTools: true}
	if probe != nil {
		config.ScriptSymbols = probe.debug
		probe.write(t, p)
	}
	host, err := app.Build(p, config, extra...)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	if probe != nil {
		probe.check(t, host)
	}
	if len(host.Modules.Modules) != len(c)+len(extra) {
		t.Fatal("missing module")
	}
	if err := host.Settings.ValidateDependencies(); err != nil {
		t.Fatal(err)
	}
	for _, a := range host.Pipeline.Assets() {
		if a.Error != "" {
			t.Fatalf("import %s: %s", a.Path, a.Error)
		}
	}
	if !cfg.Headless {
		caps := host.Engine.Caps()
		if caps.Renderer == "" || caps.Renderer == "null" {
			t.Fatal("native matrix needs a graphics device")
		}
		t.Logf("renderer=%s version=%s", caps.Renderer, caps.Version)
	}
	frame := host.Engine.FrameNumber()
	if !host.Engine.Step(matrixFrame{}) || host.Engine.FrameNumber() <= frame || host.Engine.Err() != nil {
		t.Fatal("frame did not advance", host.Engine.Err())
	}
	if err := host.Engine.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestModuleCombinationMatrix(t *testing.T) {
	checkModuleCombinations(t, engine.Config{Headless: true, HeadlessFrameTime: 1.0 / 60})
}

func checkModuleCombinations(t *testing.T, cfg engine.Config) {
	t.Helper()
	all := builtin.Default()
	var rows [][]string
	var planned int
	run := func(name string, c assembly.Catalog, extra ...module.Module) {
		planned++
		t.Run(name, func(t *testing.T) {
			t.Log(c.IDs())
			buildCatalog(t, c, cfg, extra...)
			rows = append(rows, c.IDs())
		})
	}
	run("minimal", minimumCatalog(t, all))
	run("headless", builtin.Headless())
	run("runtime", builtin.Runtime())
	run("default", all)
	run("extension", all, new(fakephys.Module))
	for _, e := range all {
		if e.ID == base.CoreID {
			continue
		}
		c := minimumCatalog(t, all, e.ID)
		run("owner-"+e.ID, c)
		for _, dep := range e.Requires {
			t.Run("without-"+e.ID+"-"+dep, func(t *testing.T) {
				types, err := assembly.NewTypes()
				if err != nil {
					t.Fatal(err)
				}
				_, err = c.Without(dep).Load(types, nil, assembly.Options{})
				if err == nil || !strings.Contains(err.Error(), dep) {
					t.Fatalf("missing %s: %v", dep, err)
				}
			})
		}
	}
	if len(rows) != planned {
		t.Logf("partial selection of %d/%d configurations", len(rows), planned)
		return
	}
	// The empty and full selections cover 00 and 11. A minimal closure witnesses each possible 01 and 10.
	possible, excluded, missing := 0, 0, 0
	for i, a := range all {
		for _, b := range all[i+1:] {
			for _, pair := range [][2]bool{{false, false}, {true, false}, {false, true}, {true, true}} {
				var requested []string
				if pair[0] {
					requested = append(requested, a.ID)
				}
				if pair[1] {
					requested = append(requested, b.ID)
				}
				matches := func(ids []string) bool {
					return slices.Contains(ids, a.ID) == pair[0] && slices.Contains(ids, b.ID) == pair[1]
				}
				required := minimumCatalog(t, all, requested...).IDs()
				descriptor := fmt.Sprintf("%s=%t %s=%t", a.ID, pair[0], b.ID, pair[1])
				if !matches(required) {
					excluded++
					t.Logf("excluded %s requires %v", descriptor, required)
					continue
				}
				possible++
				if !slices.ContainsFunc(rows, matches) {
					missing++
					t.Errorf("missing %s", descriptor)
				}
			}
		}
	}
	t.Logf("rows=%d possible=%d excluded=%d missing=%d", len(rows), possible, excluded, missing)
}
