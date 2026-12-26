package mesh

import (
	"math"
	"slices"
	"testing"

	"go.akarpov.ru/aego/contracts/navigation2d"
	"go.akarpov.ru/aego/core/mathx"
)

func TestNavMeshWallClearance(t *testing.T) {
	room := []mathx.Vec2{mathx.V2(-5, -1), mathx.V2(5, -1), mathx.V2(5, 1), mathx.V2(-5, 1)}
	for range 2 {
		mesh := NewNavMesh2D(.5)
		if mesh.AddConvexPolygon(room, 1, 0) < 0 {
			t.Fatal("lost the walkable strip")
		}
		for _, p := range []mathx.Vec2{mathx.V2(4.5, .5), mathx.V2(-4.5, -.5)} {
			if mesh.FindContainingPoly(p) < 0 {
				t.Fatalf("excluded valid corner %v", p)
			}
		}
		for _, p := range []mathx.Vec2{mathx.V2(0, .51), mathx.V2(-4.51, 0)} {
			if mesh.FindContainingPoly(p) >= 0 {
				t.Fatalf("insufficient clearance at %v", p)
			}
		}
		for _, r := range []float32{1, 1.1} {
			if got := InsetPolygon(room, r); got != nil {
				t.Fatalf("collapsed region for radius %v: %v", r, got)
			}
		}
		slices.Reverse(room)
	}
}

func TestNavMeshFunnelAcrossTurn(t *testing.T) {
	mesh := NewNavMesh2D(0)
	room := func(x, y float32) int {
		return mesh.AddConvexPolygon([]mathx.Vec2{mathx.V2(x, y), mathx.V2(x+2, y), mathx.V2(x+2, y+2), mathx.V2(x, y+2)}, 1, 0)
	}
	a, b, c := room(0, 0), room(2, 0), room(2, 2)
	mesh.ConnectPolygons(a, b, mathx.V2(2, 0), mathx.V2(2, 2))
	mesh.ConnectPolygons(b, c, mathx.V2(4, 2), mathx.V2(2, 2))
	profile := navigation2d.DefaultQueryProfile()
	profile.AgentRadius = 0
	for _, points := range [][]mathx.Vec2{
		{mathx.V2(.5, 1.5), mathx.V2(2, 2), mathx.V2(2.5, 3.5)},
		{mathx.V2(2.5, 3.5), mathx.V2(2, 2), mathx.V2(.5, 1.5)},
		{mathx.V2(.5, .5), mathx.V2(3.5, 2.5)},
	} {
		got := mesh.QueryPath(points[0], points[len(points)-1], profile, nil)
		if got.Status != navigation2d.NavSuccess || !slices.Equal(got.Waypoints, points) {
			t.Fatalf("path %v, want %v", got, points)
		}
	}
}

func TestNavMeshPortalClearance(t *testing.T) {
	m := NewNavMesh2D(.5)
	room := func(x float32) int {
		return m.AddConvexPolygon([]mathx.Vec2{mathx.V2(x, 0), mathx.V2(x+4, 0), mathx.V2(x+4, 4), mathx.V2(x, 4)}, 1, 0)
	}
	a, b := room(0), room(4)
	p := navigation2d.DefaultQueryProfile()
	start, goal := mathx.V2(2, 2), mathx.V2(6, 2)
	m.ConnectPolygons(a, b, mathx.V2(4, 1), mathx.V2(4, 2))
	if got := m.QueryPath(start, goal, p, nil); got.Status != navigation2d.NavUnreachable {
		t.Fatalf("closed portal yielded %v", got)
	}
	m.ConnectPolygons(a, b, mathx.V2(4, 1), mathx.V2(4, 3))
	opening := m.Adjacency[a][0]
	if opening.Left != mathx.V2(4, 1.5) || opening.Right != mathx.V2(4, 2.5) {
		t.Fatalf("unexpected opening: %+v", opening)
	}
	if got := m.QueryPath(start, goal, p, nil); got.Status != navigation2d.NavSuccess {
		t.Fatalf("open portal yielded %v", got)
	}
	for _, radius := range []float32{1, -1, float32(math.NaN())} {
		p.AgentRadius = radius
		if got := m.QueryPath(start, goal, p, nil); got.Status != navigation2d.NavInvalid {
			t.Fatalf("radius %v yielded %v", radius, got)
		}
	}
	if got := m.FindContainingPoly(mathx.V2(float32(math.NaN()), 2)); got != -1 {
		t.Fatalf("NaN position in polygon %d", got)
	}
}

func TestNavMeshDynamicOpeningsAndMaskedBoundary(t *testing.T) {
	m := NewNavMesh2D(0)
	room := func(x float32, tags uint32) int {
		return m.AddConvexPolygon([]mathx.Vec2{mathx.V2(x, 0), mathx.V2(x+2, 0), mathx.V2(x+2, 4), mathx.V2(x, 4)}, 1, tags)
	}
	a, b := room(0, 1), room(2, 2)
	m.ConnectPolygons(a, b, mathx.V2(2, 0), mathx.V2(2, 1))
	m.ConnectPolygons(a, b, mathx.V2(2, 3), mathx.V2(2, 4))
	p := navigation2d.DefaultQueryProfile()
	p.AgentRadius = 0
	p.Mask = 2
	start, goal := mathx.V2(1, 2), mathx.V2(3, 2)
	check := func(from, to mathx.Vec2, want navigation2d.PathStatus) {
		t.Helper()
		got := m.QueryPath(from, to, p, nil)
		if got.Status != want || got.SourceRevision != m.Revision() {
			t.Fatalf("query %v to %v: %+v, want %s", from, to, got, want)
		}
	}
	check(mathx.V2(2, 2), goal, navigation2d.NavSuccess)
	p.Mask = 0
	revision := m.Revision()
	if !m.SetPortalEnabled(a, 0, false) || !m.SetPortalEnabled(b, 0, false) || m.Revision() != revision+1 {
		t.Fatal("disabling the same opening twice must invalidate paths once")
	}
	check(start, goal, navigation2d.NavSuccess)
	m.SetPortalEnabled(b, 1, false)
	check(goal, start, navigation2d.NavUnreachable)
	check(start, goal, navigation2d.NavUnreachable)
	m.SetPortalEnabled(a, 1, true)
	m.SetRegionEnabled(b, false)
	check(start, goal, navigation2d.NavInvalid)
	m.SetRegionEnabled(b, true)
	check(goal, start, navigation2d.NavSuccess)
}

func TestNavMeshInvalidOutlinePreservesRegions(t *testing.T) {
	m := NewNavMesh2D(0)
	revision := m.Revision()
	for _, outline := range [][]mathx.Vec2{
		{mathx.V2(0, 0), mathx.V2(4, 0), mathx.V2(1, 1), mathx.V2(4, 4), mathx.V2(0, 4)},
		{mathx.V2(0, 0), mathx.V2(4, 4), mathx.V2(0, 3), mathx.V2(4, 0)},
	} {
		if id := m.AddConvexPolygon(outline, 1, 0); id >= 0 || m.Revision() != revision || len(m.Polygons) != 0 {
			t.Fatalf("invalid outline was published as region %d", id)
		}
	}
}

func TestNavMeshRepresentableBoundary(t *testing.T) {
	for _, size := range []float32{0.001, 1, 4096} {
		mesh := NewNavMesh2D(0)
		region := mesh.AddConvexPolygon([]mathx.Vec2{
			mathx.V2(-size, -size), mathx.V2(size, -size), mathx.V2(size, size), mathx.V2(-size, size),
		}, 1, 0)
		if region < 0 {
			t.Fatalf("invalid test region of size %g", size)
		}
		p := navigation2d.DefaultQueryProfile()
		p.AgentRadius = 0
		for _, sign := range []float32{-1, 1} {
			edge := sign * size
			for _, x := range []float32{edge, math.Nextafter32(edge, 0)} {
				if r := mesh.QueryPath(mathx.Vec2{}, mathx.V2(x, 0), p, nil); r.Status != navigation2d.NavSuccess {
					t.Errorf("region of size %g excludes %g", size, x)
				}
			}
			outside := math.Nextafter32(edge, sign*math.MaxFloat32)
			if r := mesh.QueryPath(mathx.Vec2{}, mathx.V2(outside, 0), p, nil); r.Status != navigation2d.NavInvalid {
				t.Errorf("region of size %g admits outside target %g", size, outside)
			}
		}
	}
}

func TestBakedMeshCorridorSupportsQueriesAtEveryWaypoint(t *testing.T) {
	rect := func(x, y float32) []mathx.Vec2 {
		return []mathx.Vec2{mathx.V2(x, y), mathx.V2(x+2, y), mathx.V2(x+2, y+2), mathx.V2(x, y+2)}
	}
	floor := [][]mathx.Vec2{rect(0, 0), rect(0, 2), rect(2, 2), rect(4, 2), rect(4, 0)}
	const radius = 0.25
	m, err := BakeNavMesh2D(floor, radius)
	if err != nil {
		t.Fatal(err)
	}
	p := navigation2d.DefaultQueryProfile()
	p.AgentRadius = radius
	start, goal := mathx.V2(1, 1), mathx.V2(5, 1)
	path := m.QueryPath(start, goal, p, nil)
	if path.Status != navigation2d.NavSuccess || len(path.Waypoints) < 3 {
		t.Fatalf("corridor: %+v", path)
	}
	for i, b := range path.Waypoints[1:] {
		a := path.Waypoints[i]
		for j := 0; j <= 32; j++ {
			pt := a.Lerp(b, float32(j)/32)
			if r := m.QueryPath(pt, goal, p, nil); r.Status != navigation2d.NavSuccess {
				t.Fatalf("cannot replan at %v: %s", pt, r.Reason)
			}
			// Distance from the centre to the missing rectangular floor.
			closest := mathx.V2(mathx.Clamp(pt.X, 2, 4), min(pt.Y, float32(2)))
			if pt.Sub(closest).Len()+0.00001 < radius {
				t.Fatalf("path loses clearance at %v", pt)
			}
		}
	}
	broken, err := BakeNavMesh2D([][]mathx.Vec2{floor[0], floor[1], floor[3], floor[4]}, radius)
	if err != nil || broken.SourceHash == m.SourceHash || broken.QueryPath(start, goal, p, nil).Status != navigation2d.NavUnreachable {
		t.Fatal("removing the bridge should disconnect the two docks and change the source hash")
	}
}

func TestNavMeshSearchAcrossFixedTicks(t *testing.T) {
	mesh := NewNavMesh2D(0)
	for i := range 16 {
		x := float32(i)
		id := mesh.AddConvexPolygon([]mathx.Vec2{mathx.V2(x, 0), mathx.V2(x+1, 0), mathx.V2(x+1, 1), mathx.V2(x, 1)}, 1, 0)
		if id != i {
			t.Fatalf("room %d received id %d", i, id)
		}
		if i > 0 {
			mesh.ConnectPolygons(i-1, i, mathx.V2(x, 0), mathx.V2(x, 1))
		}
	}
	start, goal := mathx.V2(.5, .5), mathx.V2(15.5, .5)
	profile := navigation2d.DefaultQueryProfile()
	profile.AgentRadius = 0
	query := mesh.BeginPath(7, 12, start, goal, profile)
	if r := query.Step(0, nil); r.Status != navigation2d.NavQueued || r.Expansions != 0 {
		t.Fatal(r)
	}
	reverse := mesh.BeginPath(8, 1, goal, start, profile)
	for range 4 {
		for _, work := range []*NavMeshQuery{query, reverse} {
			if r := work.Step(1, nil); r.Status != navigation2d.NavRunning || r.Expansions != 1 || len(r.Waypoints) != 0 {
				t.Fatal(r)
			}
		}
	}
	resumed := query.Clone()
	reverse.Cancel()
	if r := reverse.Step(1, nil); r.Status != navigation2d.NavCancelled || r.Expansions != 0 {
		t.Fatal(r)
	}
	expected := mesh.QueryPath(start, goal, profile, nil)
	for _, work := range []*NavMeshQuery{query, resumed} {
		for i := 4; i < 16; i++ {
			r := work.Step(1, nil)
			if r.Expansions != 1 || r.Generation != 12 || r.RequestID != 7 {
				t.Fatal(r)
			}
			if i < 15 && r.Status != navigation2d.NavRunning {
				t.Fatal(r)
			}
			if i == 15 && (r.Status != navigation2d.NavSuccess || r.TotalCost != expected.TotalCost || !slices.Equal(r.Waypoints, expected.Waypoints)) {
				t.Fatal(r, expected)
			}
		}
	}
	mesh.SetRegionEnabled(8, false)
	if r := resumed.Step(1, nil); r.Status != navigation2d.NavStale || len(r.Waypoints) != 0 || r.Expansions != 0 {
		t.Fatal(r)
	}
	if r := reverse.Step(1, nil); r.Status != navigation2d.NavCancelled {
		t.Fatal(r)
	}
}

func TestConcaveAuthoredFloorLeavesCutoutBlocked(t *testing.T) {
	floor := []mathx.Vec2{{X: 0, Y: 0}, {X: 6, Y: 0}, {X: 6, Y: 6}, {X: 4, Y: 6}, {X: 4, Y: 2}, {X: 2, Y: 2}, {X: 2, Y: 6}, {X: 0, Y: 6}}
	for _, radius := range []float32{0, .125} {
		mesh, err := BakeNavMesh2D([][]mathx.Vec2{floor}, radius)
		if err != nil {
			t.Fatal(err)
		}
		p := navigation2d.DefaultQueryProfile()
		p.AgentRadius = radius
		start, goal := mathx.V2(1, 4.5), mathx.V2(5, 4.5)
		path := mesh.QueryPath(start, goal, p, nil)
		if path.Status != navigation2d.NavSuccess {
			t.Fatalf("radius %g: %+v", radius, path)
		}
		if cut := mesh.QueryPath(start, mathx.V2(3, 4), p, nil); cut.Status != navigation2d.NavInvalid {
			t.Fatalf("cutout became walkable: %+v", cut)
		}
		for i, b := range path.Waypoints[1:] {
			a := path.Waypoints[i]
			for j := range 65 {
				pt := a.Lerp(b, float32(j)/64)
				inside := pt.X > 2 && pt.X < 4 && pt.Y > 2
				closest := mathx.V2(mathx.Clamp(pt.X, 2, 4), max(pt.Y, float32(2)))
				if inside || pt.Sub(closest).Len()+1e-5 < radius {
					t.Fatalf("radius %g path entered cutout at %v", radius, pt)
				}
			}
		}
	}
}
