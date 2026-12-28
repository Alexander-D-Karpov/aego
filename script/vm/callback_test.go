package vm_test

import (
	"testing"

	bc "go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

func TestHostCallbackRelocatesStack(t *testing.T) {
	mod := hostModule()
	mod.Functions = append(mod.Functions, fn("callback", 0, 0, 100, bc.ABC(bc.RET, 0, 0, 0)))
	m := vm.New(vm.Options{InitialStack: 3})
	var child *vm.Func
	count := 0
	loaded, err := m.Load(mod, func(imp bc.HostImport) (vm.HostFunc, bool) {
		return func(m *vm.Machine, w []vm.Value) error {
			count++
			if fl := m.Invoke(child, nil, nil, vm.NoInstance); fl != nil {
				return fl
			}
			w[0] = vm.Int(w[0].Int() + w[1].Int())
			return nil
		}, true
	})
	if err != nil {
		t.Fatal(err)
	}
	child = loaded.Func("callback")
	got, fl := m.Call(loaded.Func("h"), nil, nil)
	if fl != nil || count != 1 || got[0].Int() != 5 {
		t.Fatal(fl, count, got)
	}
}
