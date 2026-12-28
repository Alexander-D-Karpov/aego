//go:build aego_runtime

package runtime

import (
	"testing"

	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

func TestRuntimeOmitsCallRecording(t *testing.T) {
	b := prepare(t, 64, 0)
	defer b.rt.Close()
	calls := trace.NewCalls(32, nil)
	b.rt.Machine().Profile = calls
	b.rt.Machine().Probe = func(*vm.Machine, *bytecode.Function, int, *vm.Fault) { t.Fatal("player executed a probe") }
	for range 10 {
		b.frame()
	}
	if b.rt.Stats().Update != 64 || len(b.rt.Faults()) != 0 || calls.Depth() != 0 || calls.Revision() != 0 || calls.Dropped != 0 || len(calls.Snapshot(nil)) != 0 {
		t.Fatal("release recording", b.rt.Stats(), calls.Revision())
	}
}
