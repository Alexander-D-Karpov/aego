package modulecheck

import (
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/app"
	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/diag"
	"go.akarpov.ru/aego/script/vm"
	"go.akarpov.ru/aego/tests/modulecheck/fakephys"
)

type scriptProbe struct {
	debug, nested bool
}

func (s scriptProbe) write(t *testing.T, p *project.Project) {
	t.Helper()
	dir := filepath.Join(p.ScriptsDir(), "game")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	code := "package game\nfunc Check() int { return 42 }\n"
	if s.nested {
		code = "package game\nfunc Twice(x int) int { return x+x }\nfunc Check() int { return Twice(21) }\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "check.aes"), []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
}

func (s scriptProbe) check(t *testing.T, host *app.Host) {
	t.Helper()
	g, ds := host.Workspace.Build()
	if diag.HasErrors(ds) || len(g.Modules) != 1 {
		t.Fatal("build probe", ds)
	}
	for _, program := range g.Modules {
		if !s.debug {
			decoded, err := bytecode.Decode(bytecode.Encode(program))
			if err != nil {
				t.Fatal(err)
			}
			program = decoded
		}
		for _, f := range program.Functions {
			if (f.Symbols != nil) != s.debug {
				t.Fatalf("unexpected symbols in %s", f.Name)
			}
		}
		m := vm.New(vm.Options{Budget: 100})
		mod, err := m.Load(program, nil)
		if err != nil {
			t.Fatal(err)
		}
		fn := mod.Func("Check")
		if fn == nil {
			t.Fatal("missing Check")
		}
		v, fault := m.Call(fn, nil, nil)
		if fault != nil || len(v) != 1 || v[0].Int() != 42 || m.Busy() {
			t.Fatal(v, fault)
		}
	}
}

func TestAssemblyScript(t *testing.T) {
	checkKernelImports(t)
	all := builtin.Default()
	for _, profile := range []string{"debug", "release"} {
		for _, path := range []string{"direct", "nested"} {
			for _, kind := range []string{"minimal", "standard", "extension"} {
				key := profile + "/" + path + "/" + kind
				t.Run(key, func(t *testing.T) {
					catalog := all
					var extra []module.Module
					switch kind {
					case "minimal":
						catalog = minimumCatalog(t, all)
					case "extension":
						extra = append(extra, new(fakephys.Module))
					}
					probe := scriptProbe{debug: profile == "debug", nested: path == "nested"}
					runCatalog(t, catalog, engine.Config{Headless: true, HeadlessFrameTime: 1.0 / 60}, &probe, extra...)
					t.Logf("assembly %s checked", key)
				})
			}
		}
	}
}
