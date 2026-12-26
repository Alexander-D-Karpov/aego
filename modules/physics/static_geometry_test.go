package physics_test

import (
	"testing"

	"go.akarpov.ru/aego/contracts/physics2d"
	"go.akarpov.ru/aego/core/mathx"
)

type staticFixture []*physics2d.StaticChunk

func (f staticFixture) VisitStaticChunks(visit func(*physics2d.StaticChunk)) {
	for _, chunk := range f {
		visit(chunk)
	}
}

func TestStaticGeometryRaycastsAndRewind(t *testing.T) {
	f := newFixture(t)
	sc, sim := f.s, f.sim
	owner := sc.Create(sc.Root(), "Static floor")
	sc.SetPosition(owner, mathx.V2(-3, 2))
	sc.Flush()
	source := staticFixture{&physics2d.StaticChunk{ID: physics2d.StaticChunkID{Node: owner}, Groups: []physics2d.StaticSurface{{Layer: 3, Mask: ^uint32(0), Friction: 0.7, Polygons: [][]mathx.Vec2{{{}, {X: 2}, {X: 2, Y: 1}, {Y: 1}}}}}}}
	sim.SetStaticSource(func() physics2d.StaticGeometry { return source })
	ray := func(mask uint32, want bool) {
		t.Helper()
		h, ok := sim.Raycast(mathx.V2(-2, 0), mathx.V2(0, 1), 10, physics2d.QueryFilter{LayerMask: mask})
		if ok != want || ok && (h.Node != owner || h.ColliderNode != owner || h.Distance != 2) {
			t.Fatalf("ray mask=%d hit=%+v ok=%v", mask, h, ok)
		}
	}
	sim.Sync()
	ray(1<<3, true)
	ray(1, false)
	snapshot := sim.Capture(nil)
	saved := source
	source = nil
	sim.Sync()
	ray(1<<3, false)
	source = saved
	sim.Restore(snapshot)
	sim.Sync()
	ray(1<<3, true)
	sc.SetPosition(owner, mathx.V2(3, 0))
	sim.Sync()
	ray(1<<3, false)
}
