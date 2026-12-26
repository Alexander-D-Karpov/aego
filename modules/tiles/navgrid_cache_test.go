package tiles

import (
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
)

func TestNavGridConcurrentQueriesUseIndependentResults(t *testing.T) {
	g := NewNavGrid2D(DefaultGridSpec(), CellRect{MinX: 0, MinY: 0, MaxX: 7, MaxY: 7})
	for y := int32(0); y < 8; y++ {
		for x := int32(0); x < 8; x++ {
			g.SetCell(CellCoord{X: x, Y: y}, true, 1, 0)
		}
	}
	profile := DefaultQueryProfile()
	profile.SmoothPath = false
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			start, goal := mathx.V2(0.5, float32(i)+0.5), mathx.V2(7.5, float32(i)+0.5)
			var dst []mathx.Vec2
			for range 10 {
				result := g.QueryPath(start, goal, profile, dst[:0])
				if result.Status != NavSuccess || len(result.Waypoints) != 8 || result.Waypoints[0] != start || result.Waypoints[7] != goal {
					t.Errorf("unexpected concurrent result: %+v", result)
					return
				}
				dst = result.Waypoints
			}
		})
	}
	wg.Wait()
}

func TestNavGridCheapDetourAndStreamingFrontier(t *testing.T) {
	g := NewNavGrid2D(DefaultGridSpec(), CellRect{MaxX: 4, MaxY: 2})
	for x := int32(0); x <= 4; x++ {
		g.SetCell(CellCoord{X: x, Y: 1}, true, 1, 1)
		g.SetCell(CellCoord{X: x, Y: 2}, true, 0.125, 1)
	}
	p := DefaultQueryProfile()
	p.Diagonal, p.PreserveWeight = DiagNever, true
	start, goal := mathx.V2(0.5, 1.5), mathx.V2(4.5, 1.5)
	query := func() PathResult { return g.QueryPath(start, goal, p, nil) }
	if r := query(); r.Status != NavSuccess || r.TotalCost != 1.625 || len(r.Waypoints) != 7 {
		t.Fatalf("missed the cheaper detour: %+v", r)
	}
	g.SetDynamicObstacle(CellCoord{X: 2, Y: 1}, true)
	g.SetLoadedBounds(&CellRect{MaxX: 4, MaxY: 1})
	if r := query(); r.Status != NavNeedsStreaming || len(r.Waypoints) != 0 {
		t.Fatalf("used unloaded detour or reported the goal unreachable: %+v", r)
	}
	g.SetLoadedBounds(nil)
	for x := int32(0); x <= 4; x++ {
		g.SetCell(CellCoord{X: x, Y: 2}, true, 2, 1)
	}
	g.SetDynamicObstacle(CellCoord{X: 2, Y: 1}, false)
	if r := query(); r.Status != NavSuccess || r.TotalCost != 4 {
		t.Fatalf("updated terrain costs did not restore the shorter route: %+v", r)
	}
}

func TestNavGridFootprintAndInvalidQuery(t *testing.T) {
	g := NewNavGrid2D(DefaultGridSpec(), CellRect{MaxX: 4, MaxY: 4})
	for y := int32(0); y < 5; y++ {
		for x := int32(0); x < 5; x++ {
			g.SetCell(CellCoord{X: x, Y: y}, true, 1, 1)
		}
	}
	center := CellCoord{X: 2, Y: 2}
	g.SetCell(CellCoord{X: 3, Y: 2}, true, 1, 2)
	if ok, _ := g.IsCellPassable(center, 1, 1); ok {
		t.Fatal("agent footprint overlaps excluded terrain")
	}
	p := DefaultQueryProfile()
	for _, invalid := range []float32{float32(math.NaN()), float32(math.Inf(1)), math.MaxFloat32} {
		r := g.QueryPath(mathx.V2(invalid, 0), mathx.V2(0, 0), p, nil)
		if r.Status != NavInvalid || r.Expansions != 0 {
			t.Fatalf("invalid start resolved to a valid cell: %+v", r)
		}
	}
}

func TestTileNavigationResolvesWalkableAlternativeAndRemap(t *testing.T) {
	setID := ids.AssetID{Lo: 12}
	doc := asset.NewTileSetDoc(16, 16)
	doc.Remap[3] = 7
	doc.Tiles = []asset.TileDef{{ID: 7, Alternatives: []asset.TileAlternative{
		{ID: 2, Navigation: asset.TileNavMeta{Walkable: true, Cost: 0.25, Tags: 2}},
	}}}
	res := &extractTileResolver{docs: map[ids.AssetID]*asset.TileSetDoc{setID: doc}}
	layer := NewTilemapLayer("crossing", DefaultGridSpec())
	at := CellCoord{X: 1}
	tile := CellValue{Ref: TileRef{Tileset: setID, Tile: 3, Alternative: 2}}
	p := DefaultQueryProfile()
	query := func(mask uint32) PathResult {
		nav, ok := NewResolvedTileNavigation(layer, CellRect{MaxX: 2}, mathx.Mat3Identity(), res)
		if !ok {
			t.Fatal("could not build navigation")
		}
		p.Mask = mask
		return nav.QueryPath(mathx.V2(0.5, 0.5), mathx.V2(2.5, 0.5), p, nil)
	}
	layer.SetCell(at, tile)
	if r := query(3); r.Status != NavSuccess || r.TotalCost != 1.25 {
		t.Fatalf("remapped crossing failed: %+v", r)
	}
	if r := query(1); r.Status != NavUnreachable {
		t.Fatalf("crossed excluded terrain: %+v", r)
	}
	for _, alt := range []asset.AlternativeID{0, 9} {
		tile.Ref.Alternative = alt
		layer.SetCell(at, tile)
		if r := query(3); r.Status != NavUnreachable {
			t.Fatalf("crossed blocked or missing tile alternative %d: %+v", alt, r)
		}
	}
}

// Queries share a warmed 256x256 grid. A wall across the middle has a four-cell opening; each start and goal lie on opposite sides of it.
func BenchmarkNavGridHundredQueries(b *testing.B) {
	g := NewNavGrid2D(DefaultGridSpec(), CellRect{MaxX: 255, MaxY: 255})
	for y := int32(0); y < 256; y++ {
		for x := int32(0); x < 256; x++ {
			g.SetCell(CellCoord{X: x, Y: y}, x != 128 || (y >= 126 && y <= 129), 1, 1)
		}
	}
	p := DefaultQueryProfile()
	p.MaxExpansions = 256 * 256
	p.SmoothPath = false
	path := make([]mathx.Vec2, 0, 512)
	var latency [100]time.Duration
	query := func(i int) {
		start := mathx.V2(float32(85+i%35)+0.5, float32(85+i*13%80)+0.5)
		goal := mathx.V2(float32(144+i%20)+0.5, float32(90+i*11%75)+0.5)
		r := g.QueryPath(start, goal, p, path[:0])
		if r.Status != NavSuccess {
			b.Fatalf("query %d: %+v", i, r)
		}
		path = r.Waypoints
	}
	for i := range latency {
		query(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		for i := range latency {
			started := time.Now()
			query(i)
			latency[i] = time.Since(started)
		}
	}
	slices.Sort(latency[:])
	b.ReportMetric(float64(latency[49].Nanoseconds())/1e3, "p50-us/query")
	b.ReportMetric(float64(latency[94].Nanoseconds())/1e3, "p95-us/query")
}

func TestNavGridQueriesDuringTerrainChanges(t *testing.T) {
	g := NewNavGrid2D(DefaultGridSpec(), CellRect{MaxX: 2})
	for x := int32(0); x <= 2; x++ {
		g.SetCell(CellCoord{X: x}, true, 1, 1)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			g.SetCell(CellCoord{X: 1}, true, float32(i%2+1), 1)
			g.SetDynamicObstacle(CellCoord{X: 1}, i%2 == 0)
		}
	}()
	var previous uint64
	for i := 0; i < 100; i++ {
		g.IsCellPassable(CellCoord{X: 1}, 0, 1)
		r := g.QueryPath(mathx.V2(0.5, 0.5), mathx.V2(2.5, 0.5), DefaultQueryProfile(), nil)
		if r.SourceRevision < previous || r.SourceRevision > g.Revision() || (r.Status != NavSuccess && r.Status != NavUnreachable) {
			t.Errorf("inconsistent query at revision %d: %+v", previous, r)
			break
		}
		previous = r.SourceRevision
	}
	wg.Wait()
}

func TestPlacedGridCompletesInterleavedAgentQueries(t *testing.T) {
	grid := NewNavGrid2D(DefaultGridSpec(), CellRect{MaxX: 19})
	for x := range int32(20) {
		grid.SetCell(CellCoord{X: x}, true, 1, 0)
	}
	id := mathx.Mat3Identity()
	placed := &PlacedTileNavigation{grid: grid, world: id, inverse: id, clearanceScale: 1, revision: 8}
	a, b := DefaultNavAgent2D(), DefaultNavAgent2D()
	profile := DefaultQueryProfile()
	profile.MaxExpansions, profile.AllowPartial, profile.SmoothPath = 1, false, false
	from, to := mathx.V2(.5, .5), mathx.V2(19.5, .5)
	var snapshot NavAgent2D
	step := func(agent *NavAgent2D, from, to mathx.Vec2, expected PathStatus) {
		t.Helper()
		budget := agentQueryBudget{Navigator2D: placed, agent: agent, queries: 1, expansions: 1}
		result := budget.QueryPath(from, to, profile, nil)
		if result.Expansions != 1 || result.Status != expected || budget.expansions != 0 {
			t.Fatal(result)
		}
		if expected == NavSuccess && (result.TotalCost != 19 || len(result.Waypoints) != 20 || result.Waypoints[19] != to) {
			t.Fatal(result)
		}
	}
	for i := range 20 {
		status := NavRunning
		if i == 19 {
			status = NavSuccess
		}
		step(&a, from, to, status)
		step(&b, to, from, status)
		if i == 6 {
			snapshot.gridQuery = a.gridQuery.Clone()
		}
	}
	for i := 7; i < 20; i++ {
		status := NavRunning
		if i == 19 {
			status = NavSuccess
		}
		step(&snapshot, from, to, status)
	}
}
