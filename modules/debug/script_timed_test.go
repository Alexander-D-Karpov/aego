package debug

import (
	"testing"

	"go.akarpov.ru/aego/contracts/debugdraw"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

func TestTimedScriptDrawBindings(t *testing.T) {
	r := bind.New()
	installScript(r.Module(ScriptModule))
	if err := r.Freeze(); err != nil {
		t.Fatal(err)
	}
	world := engine.NewWorld("debug test")
	service := NewService(DefaultSettings())
	world.SetService(debugdraw.ServiceID, service)
	m := vm.New(vm.Options{})
	m.Env = &bind.Ctx{World: world}
	vec, color := abi.T(abi.Vec2), abi.T(abi.Color)
	call := func(name string, types []abi.TypeRef, args []vm.Value) {
		t.Helper()
		fn, ok := r.Resolve(bytecode.HostImport{Module: ScriptModule, Name: name, Sig: abi.Sig(abi.T(abi.Void), types...)})
		if !ok {
			t.Fatalf("binding %s not found", name)
		}
		if err := fn(m, args); err != nil {
			t.Fatalf("binding %s: %v", name, err)
		}
	}
	p := vm.Vec(1, 2, 0, 0)
	col := vm.Vec(1, 0.5, 0.25, 0.8)
	ttl := vm.Float(1)
	call("DrawLine", []abi.TypeRef{vec, vec, color, abi.T(abi.Float), abi.T(abi.Bool)}, []vm.Value{p, p, col, ttl, vm.Bool(true)})
	call("DrawCircle", []abi.TypeRef{vec, abi.T(abi.Float), color, abi.T(abi.Float), abi.T(abi.Bool)}, []vm.Value{p, vm.Float(3), col, ttl, vm.Bool(true)})
	call("DrawRect", []abi.TypeRef{abi.T(abi.Rect), color, abi.T(abi.Float), abi.T(abi.Bool)}, []vm.Value{vm.Vec(1, 2, 3, 4), col, ttl, vm.Bool(true)})
	call("DrawText", []abi.TypeRef{vec, abi.T(abi.String), color, abi.T(abi.Float)}, []vm.Value{p, m.NewString("label"), col, ttl})
	if service.Live() != 4 || service.prims[3].text != "label" {
		t.Fatalf("unexpected primitives: %+v", service.prims)
	}
	service.Advance(true, 0, 0.5)
	for i := range 3 {
		got, _ := service.prims[i].tint()
		if !mathx.NearlyEqual(got.A, 0.4, 1e-6) {
			t.Fatalf("primitive %d alpha = %v, want 0.4", i, got.A)
		}
	}
	if got, _ := service.prims[3].tint(); !mathx.NearlyEqual(got.A, 0.8, 1e-6) {
		t.Fatalf("game-time text faded while paused: %v", got.A)
	}
	service.Advance(true, 0, 0.5)
	if service.Live() != 1 || service.prims[0].kind != kText {
		t.Fatal("unscaled primitives did not expire while paused")
	}
	service.Advance(false, 1, 1)
	if service.Live() != 0 {
		t.Fatal("game-time text did not expire")
	}
}
