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
func benchmarkHundredQueries(b *testing.B, query func(start, goal mathx.Vec2, p QueryProfile, dst []mathx.Vec2) PathResult) {
	p := DefaultQueryProfile()
	p.MaxExpansions = 256 * 256
	p.SmoothPath = false
	path := make([]mathx.Vec2, 0, 512)
	var latency [100]time.Duration
	run := func(i int) {
		start := mathx.V2(float32(85+i%35)+0.5, float32(85+i*13%80)+0.5)
		goal := mathx.V2(float32(144+i%20)+0.5, float32(90+i*11%75)+0.5)
		r := query(start, goal, p, path[:0])
		if r.Status != NavSuccess {
			b.Fatalf("query %d: %+v", i, r)
		}
		path = r.Waypoints
	}
	for i := range latency {
		run(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		for i := range latency {
			started := time.Now()
			run(i)
			latency[i] = time.Since(started)
		}
	}
	slices.Sort(latency[:])
	b.ReportMetric(float64(latency[49].Nanoseconds())/1e3, "p50-us/query")
	b.ReportMetric(float64(latency[94].Nanoseconds())/1e3, "p95-us/query")
}

func openInWall(x, y int32) bool { return x != 128 || y >= 126 && y <= 129 }

func BenchmarkNavGridHundredQueries(b *testing.B) {
	g := NewNavGrid2D(DefaultGridSpec(), CellRect{MaxX: 255, MaxY: 255})
	for y := int32(0); y < 256; y++ {
		for x := int32(0); x < 256; x++ {
			g.SetCell(CellCoord{X: x, Y: y}, openInWall(x, y), 1, 1)
		}
	}
	benchmarkHundredQueries(b, g.QueryPath)
}

// Games search the tilemap itself.
func BenchmarkTileNavigationHundredQueries(b *testing.B) {
	setID := ids.AssetID{Lo: 12}
	doc := asset.NewTileSetDoc(16, 16)
	doc.Tiles = []asset.TileDef{
		{ID: 1, Base: asset.TileAlternative{Navigation: asset.TileNavMeta{Walkable: true, Cost: 1, Tags: 1}}},
		{ID: 2},
	}
	layer := NewTilemapLayer("ground", DefaultGridSpec())
	for y := int32(0); y < 256; y++ {
		for x := int32(0); x < 256; x++ {
			tile := asset.TileID(2)
			if openInWall(x, y) {
				tile = 1
			}
			layer.SetCell(CellCoord{X: x, Y: y}, CellValue{Ref: TileRef{Tileset: setID, Tile: tile}})
		}
	}
	res := &extractTileResolver{docs: map[ids.AssetID]*asset.TileSetDoc{setID: doc}}
	nav, ok := NewResolvedTileNavigation(layer, CellRect{MaxX: 255, MaxY: 255}, mathx.Mat3Identity(), res)
	if !ok {
		b.Fatal("could not build navigation")
	}
	benchmarkHundredQueries(b, nav.QueryPath)
}
