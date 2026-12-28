//go:build !aego_runtime && !aego_try && !aego_playground

package vm_test

import (
	"testing"
	"time"

	"go.akarpov.ru/aego/core/trace"
	bc "go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

func TestProfilerAccountsForCallback(t *testing.T) {
	mod := hostModule()
	mod.Functions[0].Name = "B"
	mod.Functions = append(mod.Functions,
		fn("A", 0, 1, 1, bc.ABx(bc.CALL, 0, 0), bc.ABx(bc.CALL, 0, 0), bc.ABC(bc.RET, 0, 1, 0)),
		fn("C", 0, 0, 1, bc.ABC(bc.RET, 0, 0, 0)))
	var child *vm.Func
	var now time.Duration
	clock := func() time.Duration { now++; return now }
	profile := trace.NewCalls(64, clock)
	m, lm := load(t, mod, map[string]vm.HostFunc{"t.add": func(m *vm.Machine, w []vm.Value) error {
		if child != nil {
			if err := m.Invoke(child, nil, nil, vm.NoInstance); err != nil {
				return err
			}
			child = nil
		}
		w[0] = vm.Int(w[0].Int() + w[1].Int())
		return nil
	}})
	child = lm.Func("C")
	m.Profile = profile
	got, err := m.Call(lm.Func("A"), nil, nil)
	want(t, got, err, 5)
	calls := profile.Snapshot(nil)
	if len(calls) != 6 || profile.Depth() != 0 || profile.Truncated != 0 {
		t.Fatal(calls)
	}
	for i, c := range calls {
		if c.Name != []string{"A", "B", "t.add", "C", "B", "t.add"}[i] ||
			c.Total != []time.Duration{11, 5, 3, 1, 3, 1}[i] ||
			c.Self != []time.Duration{3, 2, 2, 1, 2, 1}[i] ||
			c.Parent != []uint64{0, 1, 2, 3, 1, 5}[i] ||
			c.Instructions != []uint64{12, 5, 1, 1, 4, 0}[i] {
			t.Errorf("call %d: %+v", i, c)
		}
	}
}
