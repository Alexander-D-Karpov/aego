package physics

import (
	"errors"
	"testing"

	"go.akarpov.ru/aego/contracts/shapes2d"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/modules/physics/components"
	"go.akarpov.ru/aego/scene"
)

type sharedShapeFixture struct{ node ids.NodeID }

func (p *sharedShapeFixture) Append(node ids.NodeID, key string, dst *shapes2d.Buffer) error {
	if node != p.node {
		return shapes2d.ErrMissingNode
	}
	if key != "" && key != "tiles.chunk" {
		return shapes2d.ErrMissingShape
	}
	return dst.Append(shapes2d.Contour{ID: shapes2d.ID{Node: node, Part: 100}, Owner: node, Key: "tiles.chunk", Closed: true},
		[]mathx.Vec2{{}, {X: 1}, {Y: 1}})
}

func TestSharedShapeRegistryLifecycle(t *testing.T) {
	first, _ := shapeScene(t)
	firstNode := first.Create(first.Root(), "first")
	*scene.Add[components.BoxCollider2D](first, firstNode) = components.DefaultBox()
	first.Flush()
	second, _ := shapeScene(t)
	secondNode := second.Create(second.Root(), "second")
	*scene.Add[components.BoxCollider2D](second, secondNode) = components.DefaultBox()
	second.Flush()
	firstListeners, secondListeners := first.Events().Len(), second.Events().Len()

	w := engine.NewWorld("shared-shapes")
	reg := shapes2d.NewRegistry()
	tile := &sharedShapeFixture{node: first.ID(firstNode)}
	reg.Register("tiles.shapes", 20, tile)
	w.SetView(shapes2d.ServiceID, shapes2d.Provider(reg))
	firstCtx := &module.AttachContext{World: w, Scene: first}
	secondCtx := &module.AttachContext{World: w, Scene: second}
	t.Cleanup(func() { detachShapes(secondCtx); detachShapes(firstCtx) })
	if err := attachShapes(firstCtx); err != nil {
		t.Fatal(err)
	}
	if got, ok := engine.ServiceOf[*shapes2d.Registry](w, shapes2d.ServiceID); !ok || got != reg {
		t.Fatal("attach replaced the shared registry")
	}
	old, ok := engine.ServiceOf[*shapeProvider](w, physicsShapeProviderID)
	if !ok || old == nil || first.Events().Len() != firstListeners+1 {
		t.Fatal("physics provider was not registered with its scene subscription")
	}
	combined := shapes(t, reg, first.ID(firstNode), "")
	if len(combined.Contours) != 2 || combined.Contours[0].Key != components.NameBox || combined.Contours[1].Key != "tiles.chunk" {
		t.Fatalf("unexpected provider order or missing geometry: %+v", combined.Contours)
	}
	if err := attachShapes(firstCtx); err != nil {
		t.Fatal(err)
	}
	if same, ok := engine.ServiceOf[*shapeProvider](w, physicsShapeProviderID); !ok || same != old || first.Events().Len() != firstListeners+1 {
		t.Fatal("repeated attach replaced the provider or duplicated its subscription")
	}
	if got := shapes(t, reg, first.ID(firstNode), ""); len(got.Contours) != 2 {
		t.Fatalf("repeated attach duplicated geometry: %+v", got.Contours)
	}

	if err := attachShapes(secondCtx); err != nil {
		t.Fatal(err)
	}
	current, ok := engine.ServiceOf[*shapeProvider](w, physicsShapeProviderID)
	if !ok || current == nil || current == old || first.Events().Len() != firstListeners || second.Events().Len() != secondListeners+1 {
		t.Fatal("scene replacement did not transfer the physics provider")
	}
	var oldOutput shapes2d.Buffer
	if err := old.Append(first.ID(firstNode), "", &oldOutput); !errors.Is(err, shapes2d.ErrClosed) {
		t.Fatalf("old physics provider remained usable: %v", err)
	}
	detachShapes(firstCtx)
	if got, ok := engine.ServiceOf[*shapeProvider](w, physicsShapeProviderID); !ok || got != current {
		t.Fatal("stale detach removed the current physics provider")
	}
	if got := shapes(t, reg, second.ID(secondNode), ""); len(got.Contours) != 1 || got.Contours[0].Key != components.NameBox {
		t.Fatalf("replacement scene geometry: %+v", got.Contours)
	}

	detachShapes(secondCtx)
	if _, ok := w.ServiceAny(physicsShapeProviderID); ok || second.Events().Len() != secondListeners {
		t.Fatal("detach retained the physics provider or its subscription")
	}
	if got, ok := engine.ServiceOf[*shapes2d.Registry](w, shapes2d.ServiceID); !ok || got != reg {
		t.Fatal("detach removed the registry shared with another provider")
	}
	if got := shapes(t, reg, first.ID(firstNode), ""); len(got.Contours) != 1 || got.Contours[0].Key != "tiles.chunk" {
		t.Fatalf("detach removed or altered the other provider: %+v", got.Contours)
	}
	w.EachOwner(func(id string, _ any) {
		if id == shapes2d.ServiceID || id == physicsShapeProviderID {
			t.Fatalf("shared geometry view was registered as an owner: %s", id)
		}
	})
}

func TestAttachShapesRejectsNonRegistryProvider(t *testing.T) {
	s, _ := shapeScene(t)
	w := engine.NewWorld("foreign-shapes")
	other := &sharedShapeFixture{node: s.ID(s.Root())}
	w.SetView(shapes2d.ServiceID, shapes2d.Provider(other))
	before := s.Events().Len()
	if err := attachShapes(&module.AttachContext{World: w, Scene: s}); err == nil {
		t.Fatal("attach accepted an existing non-registry provider")
	}
	if got, ok := w.ServiceAny(shapes2d.ServiceID); !ok || got != other || s.Events().Len() != before {
		t.Fatal("failed attach changed the existing provider or scene subscriptions")
	}
	if _, ok := w.ServiceAny(physicsShapeProviderID); ok {
		t.Fatal("failed attach installed a physics provider")
	}
}
