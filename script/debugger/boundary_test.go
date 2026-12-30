//go:build !aego_playground && !aego_try

package debugger

import (
	"bytes"
	"errors"
	"testing"
	"testing/fstest"

	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/diag"
	"go.akarpov.ru/aego/script/vm"
	"go.akarpov.ru/aego/script/workspace"
)

type boundary struct {
	*Session
	reject             bool
	rejectChild        bool
	m                  *vm.Machine
	entry              *vm.Func
	abort              bool
	calls, done, score int
	fault              *vm.Fault
	depth              int
}

func atBoundary(t *testing.T, test func(*testing.T, bool, bool)) {
	t.Helper()
	for _, path := range []string{"plain", "callback"} {
		for _, end := range []string{"return", "abort"} {
			t.Run(path+"/"+end, func(t *testing.T) { test(t, path == "callback", end == "abort") })
		}
	}
}

func compileBoundary(t *testing.T, src string, debug bool) *bytecode.Module {
	t.Helper()
	tab := abi.NewTable()
	for _, name := range []string{"Run", "Mark", "Nested"} {
		sig := abi.Sig(abi.T(abi.Void))
		if name == "Mark" {
			sig = abi.Sig(abi.T(abi.Void), abi.T(abi.Int))
		}
		if err := tab.AddFunc("aego/testhost", name, sig); err != nil {
			t.Fatal(err)
		}
	}
	tab.Freeze()
	fs := fstest.MapFS{"scripts/game/main.aes": &fstest.MapFile{Data: []byte(src)}}
	ws, err := workspace.Open(workspace.Config{FS: fs, Bindings: tab, Debug: debug})
	if err != nil {
		t.Fatal(err)
	}
	g, ds := ws.Build()
	if diag.HasErrors(ds) || len(g.Modules) != 1 {
		var out bytes.Buffer
		diag.Print(&out, g.Sources, ds)
		t.Fatal(out.String())
	}
	for _, mod := range g.Modules {
		return mod
	}
	return nil
}

const nestedHostSource = `func Body(){
 testhost.Mark(1)
 testhost.Nested()
 testhost.Mark(3)
}
func Child(){
 testhost.Mark(2)
}`

const header = "package game\nimport \"aego/testhost\"\n"

func harness(t *testing.T, callback, abort bool, src string, budget uint64) *boundary {
	t.Helper()
	program := compileBoundary(t, header+src+"\nfunc Main(){testhost.Run()}\n", true)
	return loadBoundary(t, callback, abort, program, budget)
}

func loadBoundary(t *testing.T, callback, abort bool, program *bytecode.Module, budget uint64) *boundary {
	t.Helper()
	b := &boundary{Session: new(Session), abort: abort, m: vm.New(vm.Options{InitialStack: 1, Budget: budget})}
	var body, child *vm.Func
	mod, err := b.m.Load(program, func(imp bytecode.HostImport) (vm.HostFunc, bool) {
		switch imp.Name {
		case "Nested":
			return func(m *vm.Machine, w []vm.Value) error {
				if fl := m.Invoke(child, nil, nil, vm.NoInstance); fl != nil {
					return fl
				}
				return nil
			}, true
		case "Run":
			return func(m *vm.Machine, w []vm.Value) error {
				b.calls++
				if fl := m.Invoke(body, nil, nil, vm.NoInstance); fl != nil {
					return fl
				}
				return nil
			}, true
		case "Mark":
			return func(m *vm.Machine, w []vm.Value) error {
				if b.reject || (b.rejectChild && w[0].Int() == 2) {
					return errors.New("cancelled by host")
				}
				b.score = 10*b.score + int(w[0].Int())
				return nil
			}, true
		}
		return nil, false
	})
	if err != nil {
		t.Fatal(err)
	}
	body = mod.Func("Body")
	child = mod.Func("Child")
	b.entry = body
	if callback {
		b.entry = mod.Func("Main")
		b.depth = 1
	}
	b.Bind(1, []*bytecode.Module{program})
	t.Cleanup(b.Cancel)
	return b
}

func (b *boundary) run() {
	b.Drive(b.m, func() {
		_, b.fault = b.m.Call(b.entry, nil, nil)
		b.done++
	})
}
