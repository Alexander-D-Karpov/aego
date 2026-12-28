//go:build !aego_runtime && !aego_playground && !aego_try

package debugger

import (
	"bytes"
	"runtime"
	"testing"
	"testing/fstest"

	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/diag"
	"go.akarpov.ru/aego/script/vm"
	"go.akarpov.ru/aego/script/workspace"
)

func program(t *testing.T, src string, budget uint64) (*vm.Machine, *vm.Module) {
	t.Helper()
	ws, err := workspace.Open(workspace.Config{FS: fstest.MapFS{"scripts/game/main.aes": &fstest.MapFile{Data: []byte("package game\n" + src)}}, Debug: true})
	if err != nil {
		t.Fatal(err)
	}
	g, ds := ws.Build()
	if diag.HasErrors(ds) {
		var out bytes.Buffer
		diag.Print(&out, g.Sources, ds)
		t.Fatal(out.String())
	}
	m := vm.New(vm.Options{InitialStack: 1, Budget: budget})
	for _, mod := range g.Modules {
		loaded, err := m.Load(mod, nil)
		if err != nil {
			t.Fatal(err)
		}
		return m, loaded
	}
	t.Fatal("missing script")
	return nil, nil
}

func TestSuspendNested(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	m, mod := program(t, `func A() int { return B(3) }
func B(n int) int { return C(n+1) }
func C(n int) int { return n+2 }
`, 100)
	var owner owner
	var stack []string
	var result int64
	var fault *vm.Fault
	var started, finished int
	probe := func(m *vm.Machine, f *bytecode.Function, pc int, fl *vm.Fault) {
		if f.Name != "C" || pc != 0 {
			return
		}
		for i := range m.Depth() {
			s, _ := m.Site(i, pc)
			stack = append(stack, s.Function)
		}
		owner.pause(m)
	}
	run := func() {
		started++
		v, fl := m.Call(mod.Func("A"), nil, nil)
		fault = fl
		if fl == nil {
			result = v[0].Int()
		}
		finished++
	}
	for i := range 100 {
		stack = nil
		owner.run(m, probe, run)
		if !m.Busy() || len(stack) != 3 || stack[0] != "C" || stack[1] != "B" || stack[2] != "A" || finished != 0 {
			t.Fatal("stop", i, stack, fault)
		}
		if i < 99 {
			owner.cancel()
		} else {
			owner.resume()
		}
		if m.Busy() || m.Probe != nil || owner.next != nil {
			t.Fatal("not released")
		}
	}
	if started != 100 || finished != 1 || fault != nil || result != 6 {
		t.Fatal(started, finished, result, fault)
	}
}
