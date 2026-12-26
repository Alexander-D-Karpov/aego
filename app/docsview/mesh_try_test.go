//go:build aego_editor

package docsview

import (
	"encoding/json"
	"testing"

	"go.akarpov.ru/aego/app/playground"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/docs"
	"go.akarpov.ru/aego/modules/render2d"
	"go.akarpov.ru/aego/scene"
)

// This executes the real docs Try session with its existing loader, editor mutation and reset.
func TestMesh2DTryLoadsEditsAndResets(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	var entry docs.Entry
	for _, candidate := range p.TryScenes() {
		if candidate.ID == "engine.Mesh2D" {
			entry = candidate
			break
		}
	}
	if entry.Try == "" || entry.TrySelect != "engine.Mesh2D" {
		t.Fatal("the Mesh2D component does not own a selectable Try scene")
	}
	a := newHeadless(t)
	request, err := json.Marshal(map[string]any{"scene": entry.Try, "select": entry.TrySelect, "artifacts": entry.TryArtifacts})
	if err != nil {
		t.Fatal(err)
	}
	if reply := a.Call("load", request); reply.Error != "" {
		t.Fatal(reply.Error)
	}
	if err := a.Step(10); err != nil {
		t.Fatal(err)
	}
	arrow, err := ids.ParseAssetID("aef83400000000000000000000000002")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.loader.Mesh(arrow); !ok {
		t.Fatal("the prepared arrow mesh is unavailable")
	}
	order := func() int32 {
		t.Helper()
		sc := a.session.Controller().Scene()
		if sc == nil {
			t.Fatal("Try runtime is not running")
		}
		node := sc.Find(sc.Root(), "Mesh 2D")
		mesh, ok := scene.Get[render2d.Mesh2D](sc, node)
		if !ok || mesh.Mesh.ID != arrow {
			t.Fatal("Try runtime lost the component or its mesh")
		}
		return mesh.Order
	}
	if got := order(); got != 2 {
		t.Fatalf("initial mesh order = %d, want 2", got)
	}
	world := a.session.Controller().World()
	beforeFrame := a.session.State().Frames
	if err := a.session.Set("engine.Mesh2D", "order", 0); err != nil {
		t.Fatal(err)
	}
	if err := a.Step(2); err != nil {
		t.Fatal(err)
	}
	if got := order(); got != 0 {
		t.Fatalf("edited mesh order = %d, want 0", got)
	}
	for _, change := range []struct {
		apply func() error
		order int32
	}{{a.session.Undo, 2}, {a.session.Redo, 0}} {
		if err := change.apply(); err != nil {
			t.Fatal(err)
		}
		if err := a.Step(1); err != nil {
			t.Fatal(err)
		}
		if got := order(); got != change.order {
			t.Fatalf("order = %d, want %d", got, change.order)
		}
	}
	if a.session.Controller().World() != world || a.session.State().Frames <= beforeFrame || a.session.State().Restarts != 0 {
		t.Fatal("live edits or Undo/Redo replaced the running mesh world")
	}
	if err := a.session.Reset(); err != nil {
		t.Fatal(err)
	}
	if err := a.Step(2); err != nil {
		t.Fatal(err)
	}
	if got := order(); got != 2 {
		t.Fatalf("reset mesh order = %d, want 2", got)
	}
	if errors := errorsOf(a); len(errors) > 0 {
		t.Fatalf("Mesh2D Try faults: %v", errors)
	}
}
