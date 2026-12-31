package grid

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"go.akarpov.ru/aego/contracts/navigation2d"
	"go.akarpov.ru/aego/core/grid2d"
	"go.akarpov.ru/aego/core/mathx"
)

func TestNavGridSearchReuseAndEpochWrap(t *testing.T) {
	g := NewNavGrid2D(grid2d.DefaultGridSpec(), CellRect{MinX: -4, MinY: -4, MaxX: 4, MaxY: 4})
	for y := int32(-4); y <= 4; y++ {
		for x := int32(-4); x <= 4; x++ {
			g.SetCell(CellCoord{X: x, Y: y}, true, 1, 0)
		}
	}
	profile := navigation2d.DefaultQueryProfile()
	profile.Diagonal = navigation2d.DiagNever
	profile.SmoothPath = false
	start, goal := mathx.V2(-3.5, -3.5), mathx.V2(3.5, 3.5)
	result := g.QueryPath(start, goal, profile, make([]mathx.Vec2, 0, 81))
	if result.Status != navigation2d.NavSuccess || result.TotalCost != 14 || len(result.Waypoints) != 15 {
		t.Fatalf("unexpected path: %+v", result)
	}
	want := slices.Clone(result.Waypoints)
	for range 3 {
		result = g.QueryPath(start, goal, profile, result.Waypoints[:0])
		if result.Status != navigation2d.NavSuccess || result.TotalCost != 14 || !slices.Equal(result.Waypoints, want) {
			t.Fatalf("reused search changed result: %+v", result)
		}
	}
	if n := testing.AllocsPerRun(20, func() {
		result = g.QueryPath(start, goal, profile, result.Waypoints[:0])
	}); n != 0 {
		t.Fatalf("repeated path query allocated: %v", n)
	}
	g.searchEpoch = math.MaxUint32
	result = g.QueryPath(start, goal, profile, result.Waypoints[:0])
	if result.Status != navigation2d.NavSuccess || !slices.Equal(result.Waypoints, want) || g.searchEpoch != 1 {
		t.Fatalf("search changed after epoch wrap: %+v", result)
	}

	g.SetDynamicObstacle(CellCoord{X: 0, Y: 0}, true)
	profile.SmoothPath = true
	result = g.QueryPath(start, goal, profile, result.Waypoints[:0])
	if result.Status != navigation2d.NavSuccess || result.SourceRevision != g.Revision() {
		t.Fatalf("search after obstacle update: %+v", result)
	}
	for _, waypoint := range result.Waypoints {
		if g.Grid.LocalToCell(waypoint) == (CellCoord{X: 0, Y: 0}) {
			t.Fatal("path used a blocked cell")
		}
	}
	if n := testing.AllocsPerRun(20, func() {
		result = g.QueryPath(start, goal, profile, result.Waypoints[:0])
	}); n != 0 {
		t.Fatalf("repeated smoothed path query allocated: %v", n)
	}
}

func TestGridRequestBudgetRewindAndInvalidation(t *testing.T) {
	g := NewNavGrid2D(grid2d.DefaultGridSpec(), CellRect{MinX: -5, MaxX: 4})
	for x := int32(-5); x <= 4; x++ {
		g.SetCell(CellCoord{X: x}, true, 1, 1)
	}
	start, goal := mathx.V2(-4.5, .5), mathx.V2(4.5, .5)
	p := navigation2d.DefaultQueryProfile()
	p.PreserveWeight = true
	expected := g.QueryPath(start, goal, p, nil)
	if expected.Status != navigation2d.NavSuccess || expected.TotalCost != 9 {
		t.Fatal(expected)
	}
	q := g.BeginPath(77, 80, start, goal, p)
	if r := q.Step(0, nil); r.Status != navigation2d.NavQueued || r.Expansions != 0 {
		t.Fatal(r)
	}
	if r := q.Step(2, nil); r.Status != navigation2d.NavRunning || r.Expansions != 2 || len(r.Waypoints) > 0 {
		t.Fatal(r)
	}
	snapshot, cancelled, stale := q.Clone(), q.Clone(), q.Clone()
	cancelled.Cancel()
	for i, query := range []*NavGridQuery{q, snapshot} {
		spent := 2
		for {
			r := query.Step(i+1, nil)
			if r.Expansions < 1 || r.Expansions > i+1 || r.RequestID != 77 || r.Generation != 80 || r.SourceRevision != expected.SourceRevision {
				t.Fatal(r)
			}
			spent += r.Expansions
			if spent > expected.Expansions {
				t.Fatal("repeated expansions after resume")
			}
			if r.Status == navigation2d.NavRunning {
				continue
			}
			if r.Status != navigation2d.NavSuccess || spent != expected.Expansions || !slices.Equal(r.Waypoints, expected.Waypoints) {
				t.Fatal(r)
			}
			r.Waypoints[0] = goal
			if again := query.Step(1, nil); again.Expansions != 0 || !slices.Equal(again.Waypoints, expected.Waypoints) {
				t.Fatal(again)
			}
			break
		}
	}
	g.SetDynamicObstacle(CellCoord{}, true)
	if stale.Matches(g, start, goal, p) {
		t.Fatal("obstacle did not invalidate the request")
	}
	for _, query := range []*NavGridQuery{q, stale} {
		if r := query.Step(1, nil); r.Status != navigation2d.NavStale || r.Expansions != 0 || len(r.Waypoints) != 0 {
			t.Fatal(r)
		}
	}
	if r := cancelled.Step(1, nil); r.Status != navigation2d.NavCancelled || r.Expansions != 0 {
		t.Fatal(r)
	}
}

// pathCost relaxes every step until nothing improves and shares no code with the search.
func pathCost(g *NavGrid2D, start, goal CellCoord, clearance int32, p navigation2d.QueryProfile) (float32, bool) {
	cost := map[CellCoord]float32{start: 0}
	open := func(x, y int32) (float32, bool) {
		ok, c := g.IsCellPassable(CellCoord{X: x, Y: y}, clearance, p.Mask)
		return c, ok
	}
	for changed := true; changed; {
		changed = false
		for y := g.Bounds.MinY; y <= g.Bounds.MaxY; y++ {
			for x := g.Bounds.MinX; x <= g.Bounds.MaxX; x++ {
				from, ok := cost[CellCoord{X: x, Y: y}]
				for i := int32(0); ok && i < 9; i++ {
					dx, dy := i%3-1, i/3-1
					step := float32(1)
					if dx != 0 && dy != 0 {
						step = 1.41421356
						_, a := open(x+dx, y)
						_, b := open(x, y+dy)
						if p.Diagonal == navigation2d.DiagNever || p.Diagonal == navigation2d.DiagNoCornerCut && !(a && b) {
							continue
						}
					}
					c, passable := open(x+dx, y+dy)
					next := CellCoord{X: x + dx, Y: y + dy}
					if old, seen := cost[next]; passable && (!seen || from+step*c < old-1e-3) {
						cost[next], changed = from+step*c, true
					}
				}
			}
		}
	}
	c, ok := cost[goal]
	return c, ok
}

func TestPathsAreCheapestOnRandomGrids(t *testing.T) {
	for seed := range uint64(120) {
		r := rand.New(rand.NewPCG(seed, 4))
		size := int32(4 + r.IntN(9))
		g := NewNavGrid2D(grid2d.DefaultGridSpec(), CellRect{MaxX: size, MaxY: size})
		for y := int32(0); y <= size; y++ {
			for x := int32(0); x <= size; x++ {
				g.SetCell(CellCoord{X: x, Y: y}, r.IntN(4) > 0, []float32{0.5, 1, 1, 3}[r.IntN(4)], uint32(r.IntN(3)))
			}
		}
		for _, diagonal := range []navigation2d.DiagonalPolicy{navigation2d.DiagNever, navigation2d.DiagNoCornerCut, navigation2d.DiagAlways} {
			p := navigation2d.DefaultQueryProfile()
			p.Diagonal, p.SmoothPath, p.Mask = diagonal, false, uint32(r.IntN(3))
			p.AgentRadius = []float32{0, 0, 0.9}[r.IntN(3)]
			start, goal := CellCoord{X: r.Int32N(size), Y: r.Int32N(size)}, CellCoord{X: r.Int32N(size), Y: r.Int32N(size)}
			clearance := g.ClearanceCells(p.AgentRadius)
			if ok, _ := g.IsCellPassable(start, clearance, p.Mask); !ok || start == goal {
				continue
			}
			want, reachable := pathCost(g, start, goal, clearance, p)
			res := g.QueryPath(g.Grid.CellCenterLocal(start), g.Grid.CellCenterLocal(goal), p, nil)
			if (res.Status == navigation2d.NavSuccess) != reachable || reachable && math.Abs(float64(res.TotalCost-want)) > 0.02 {
				t.Fatalf("seed %d, diagonal %d: %s at cost %v, want reachable=%v at %v", seed, diagonal, res.Status, res.TotalCost, reachable, want)
			}
		}
	}
}
