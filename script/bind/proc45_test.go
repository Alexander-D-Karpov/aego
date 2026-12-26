package bind

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

func putProcArg[T any](t *testing.T, r *Registry, m *vm.Machine, stack []vm.Value, offset *int, value T) {
	t.Helper()
	c, err := codecOf[T](r)
	if err != nil {
		t.Fatal(err)
	}
	c.put(m, stack[*offset:], value)
	*offset += c.slots
}

func TestProcFourAndFiveArguments(t *testing.T) {
	r := New()
	mod := r.Module("test")
	wantTransform := scene.Transform2D{Position: mathx.V2(2, 3), Rotation: 0.5, Scale: mathx.V2(4, 5)}
	wantNode := scene.NodeHandle{Index: 7, Gen: 2}
	called4, called5 := false, false
	Proc4(mod, "Four", func(_ *Ctx, tr scene.Transform2D, v mathx.Vec2, text string, flag bool) {
		called4 = tr == wantTransform && v == mathx.V2(6, 7) && text == "hello" && flag
	})
	Proc5(mod, "Five", func(_ *Ctx, node scene.NodeHandle, n int64, v mathx.Vec2, f float32, flag bool) {
		called5 = node == wantNode && n == 9 && v == mathx.V2(10, 11) && f == 0.25 && flag
	})
	if err := r.Freeze(); err != nil {
		t.Fatal(err)
	}
	m := vm.New(vm.Options{})
	m.Env = &Ctx{}
	stack := make([]vm.Value, 16)
	offset := 0
	putProcArg(t, r, m, stack, &offset, wantTransform)
	putProcArg(t, r, m, stack, &offset, mathx.V2(6, 7))
	putProcArg(t, r, m, stack, &offset, "hello")
	putProcArg(t, r, m, stack, &offset, true)
	four, ok := r.Resolve(bytecode.HostImport{Module: "test", Name: "Four", Sig: abi.Sig(abi.T(abi.Void), abi.T(abi.Transform2D), abi.T(abi.Vec2), abi.T(abi.String), abi.T(abi.Bool))})
	if !ok {
		t.Fatal("four-argument procedure was not registered")
	}
	if err := four(m, stack[:offset]); err != nil || !called4 {
		t.Fatalf("four-argument procedure: called=%v err=%v", called4, err)
	}

	offset = 0
	putProcArg(t, r, m, stack, &offset, wantNode)
	putProcArg(t, r, m, stack, &offset, int64(9))
	putProcArg(t, r, m, stack, &offset, mathx.V2(10, 11))
	putProcArg(t, r, m, stack, &offset, float32(0.25))
	putProcArg(t, r, m, stack, &offset, true)
	five, ok := r.Resolve(bytecode.HostImport{Module: "test", Name: "Five", Sig: abi.Sig(abi.T(abi.Void), abi.T(abi.NodeRef), abi.T(abi.Int), abi.T(abi.Vec2), abi.T(abi.Float), abi.T(abi.Bool))})
	if !ok {
		t.Fatal("five-argument procedure was not registered")
	}
	if err := five(m, stack[:offset]); err != nil || !called5 {
		t.Fatalf("five-argument procedure: called=%v err=%v", called5, err)
	}
}
