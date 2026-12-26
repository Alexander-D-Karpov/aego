package integration

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/gameui"
	actions "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/scene"
)

func TestGameUIScreenAction(t *testing.T) {
	app, _ := openExample(t, "ui-coop")
	sc := app.Scene
	node := sc.Find(sc.Root(), "Console")
	root, ok := scene.Get[gameui.UIRoot](sc, node)
	if !ok || root.Document.IsZero() {
		t.Fatal("missing UI document")
	}
	w := app.Engine.MainWorld()
	host := gameui.Of(w)
	plat := app.Engine.Platform().(*headless.Platform)
	in := actions.Of(w)
	step := func() {
		t.Helper()
		if !app.Engine.Step(app.Driver()) {
			t.Fatal("engine stopped")
		}
		if faults := app.Scripts.Faults(); len(faults) != 0 {
			t.Fatal(faults[0].Fault.Message)
		}
		if in.Pressed("Jump") || in.Held("Jump") || in.Released("Jump") {
			t.Fatal("UI input leaked to Jump")
		}
	}
	if host == nil || in == nil {
		t.Fatal("world services absent")
	}
	step()
	if err := host.ScreenError(node); err != nil {
		t.Fatal(err)
	}
	inst, ok := app.Scripts.InstanceOf(node, "station.demo.Console")
	if !ok {
		t.Fatal("missing console script")
	}
	check := func(n int64, x float32) {
		t.Helper()
		val, ok := app.Scripts.Field(inst, "presses")
		if !ok || val.Int() != n || sc.Local(node).Position.X != x {
			t.Fatalf("expected %d callbacks and x=%v, got %d and %v, field=%t, metrics=%+v", n, x, val.Int(), sc.Local(node).Position.X, ok, app.Engine.Metrics())
		}
	}
	mouse := func(kind platform.EventKind, x, y float32) {
		plat.Push(platform.Event{Kind: kind, Mouse: input.MouseEvent{Pos: mathx.Vec2{X: x, Y: y}, Button: input.MouseLeft}})
		step()
	}
	mouse(platform.EvMouseDown, 776, 474)
	step()
	check(0, -2)
	mouse(platform.EvMouseUp, 776, 474)
	step()
	check(1, 2)
	mouse(platform.EvMouseDown, 500, 474)
	mouse(platform.EvMouseUp, 100, 350)
	step()
	check(1, 2)
	key := func(kind platform.EventKind) {
		plat.Push(platform.Event{Kind: kind, Key: input.KeyEvent{Scan: input.KeyEnter}})
		step()
	}
	key(platform.EvKeyDown)
	step()
	step()
	check(2, -2)
	root.Visible = false
	step()
	key(platform.EvKeyUp)
	check(2, -2)
	if err := host.ScreenError(node); err == nil {
		t.Fatal("hidden screen still mounted")
	}
}
