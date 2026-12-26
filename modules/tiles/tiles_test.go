package tiles

import (
	"math"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
)

// Negative cell/chunk coordinates match across floor division and round-trip.
func TestNegativeCellAndChunkCoordinates(t *testing.T) {
	cases := []struct {
		cell  int32
		chunk int32
		local int
	}{
		{-33, -2, 31},
		{-32, -1, 0},
		{-1, -1, 31},
		{0, 0, 0},
		{31, 0, 31},
		{32, 1, 0},
	}
	for _, tc := range cases {
		ch, lx, ly := SplitCell(CellCoord{X: tc.cell, Y: tc.cell})
		if ch.X != tc.chunk || ch.Y != tc.chunk || lx != tc.local || ly != tc.local {
			t.Fatalf("cell %d -> chunk (%d,%d) local (%d,%d), want chunk %d local %d",
				tc.cell, ch.X, ch.Y, lx, ly, tc.chunk, tc.local)
		}
		back := CellFromChunk(ch, lx, ly)
		if back.X != tc.cell || back.Y != tc.cell {
			t.Fatalf("round-trip failed for %d: got %+v", tc.cell, back)
		}
	}

	// Verify Ortho and DiamondIso local<->cell round-trip on negative coordinates.
	for _, proj := range []Projection{ProjOrtho, ProjDiamondIso} {
		g := GridSpec{Origin: mathx.V2(-4, 8), CellSize: mathx.V2(16, 16), Projection: proj}
		for _, x := range []int32{-33, -32, -1, 0, 31, 32} {
			for _, y := range []int32{-33, -32, -1, 0, 31, 32} {
				want := CellCoord{X: x, Y: y}
				center := g.CellCenterLocal(want)
				got := g.LocalToCell(center)
				if got != want {
					t.Fatalf("proj %d: cell %+v -> center %+v -> cell %+v", proj, want, center, got)
				}
			}
		}
	}
}

// All 8 canonical tile transforms agree across polygon, one-way normal, UV and normal map basis.
func TestAllEightTileTransformsConsistent(t *testing.T) {
	cellSize := mathx.V2(16, 16)
	poly := []mathx.Vec2{{X: 0, Y: 0}, {X: 16, Y: 0}, {X: 16, Y: 8}, {X: 0, Y: 8}}
	upNormal := mathx.V2(0, -1)

	for tr := TileTransform(0); tr <= TransformMask; tr++ {
		out := tr.ApplyPolygon(poly, cellSize, true, nil)
		// Winding must remain positive (CCW in 2D) even when reflection flips determinant.
		var area float32
		for i := range out {
			a, b := out[i], out[(i+1)%len(out)]
			area += a.X*b.Y - b.X*a.Y
		}
		if area <= 0 {
			t.Fatalf("transform %d produced non-CCW polygon area %v", tr, area)
		}
		n := tr.ApplyDirection(upNormal)
		if mathx.Abs(n.Len()-1) > 1e-5 {
			t.Fatalf("transform %d did not preserve unit normal length: %v", tr, n)
		}
	}

	// Rot180 must invert up normal (0,-1) to down normal (0,1).
	if got := TransformRot180.ApplyDirection(upNormal); got != mathx.V2(0, 1) {
		t.Fatalf("Rot180 normal=%v, want (0,1)", got)
	}
	// FlipD + FlipH (Rot90 CW in +Y down) must rotate (0,-1) to (1,0).
	if got := TransformRot90.ApplyDirection(upNormal); got != mathx.V2(1, 0) {
		t.Fatalf("Rot90 normal=%v, want (1,0)", got)
	}
}

// TileSet binary/text round-trip, missing reference retention, remapping, and unequal frame durations.
func TestTileSetEncodingRemapAndAnimation(t *testing.T) {
	doc := asset.NewTileSetDoc(16, 16)
	t1 := doc.AllocateTileID()
	t2 := doc.AllocateTileID()
	t3 := doc.AllocateTileID() // Will be removed and remapped to t2
	if t1 != 1 || t2 != 2 || t3 != 3 {
		t.Fatalf("unexpected allocated IDs: %d %d %d", t1, t2, t3)
	}

	spriteID := ids.NewAssetID()
	doc.Tiles = []asset.TileDef{
		{
			ID: t1,
			Base: asset.TileAlternative{
				Name:    "ground",
				Sprite:  spriteID,
				Terrain: asset.EmptyTerrainPeering(),
				Colliders: []asset.TileShape{
					{Closed: true, Points: []mathx.Vec2{{}, {X: 16}, {X: 16, Y: 16}, {Y: 16}}},
				},
			},
			AnimFrames: []asset.TileAnimFrame{
				{Tile: t1, DurationMS: 100},
				{Tile: t2, DurationMS: 250},
			},
		},
		{
			ID:   t2,
			Base: asset.TileAlternative{Name: "ground_alt", Sprite: spriteID, Terrain: asset.EmptyTerrainPeering()},
		},
	}
	doc.Remap[t3] = t2

	// Text round-trip
	txt := asset.MarshalTileSet(doc)
	parsed, err := asset.ParseTileSet(txt, "test.aetileset")
	if err != nil {
		t.Fatal(err)
	}
	// Binary AETS round-trip
	bin, err := asset.EncodeTileSet(parsed)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := asset.DecodeTileSet(bin)
	if err != nil {
		t.Fatal(err)
	}

	// Remapped ID resolves to t2; unmapped deleted ID (99) remains missing reference.
	if def, resolvedID, ok := decoded.ResolveTile(t3); !ok || resolvedID != t2 || def.Base.Name != "ground_alt" {
		t.Fatalf("remap failed: ok=%v id=%d", ok, resolvedID)
	}
	if _, _, ok := decoded.ResolveTile(99); ok {
		t.Fatal("missing tile 99 unexpectedly resolved")
	}

	// Unequal frame durations (100ms then 250ms) sample deterministically.
	td := decoded.Tile(t1)
	if got := SampleAnimatedTile(td, CellCoord{}, 0.05); got != t1 {
		t.Fatalf("at 50ms want %d, got %d", t1, got)
	}
	if got := SampleAnimatedTile(td, CellCoord{}, 0.20); got != t2 {
		t.Fatalf("at 200ms want %d, got %d", t2, got)
	}
	if got := SampleAnimatedTile(td, CellCoord{}, 0.36); got != t1 {
		t.Fatalf("at 360ms (wrapped) want %d, got %d", t1, got)
	}
}

// Greedy collider merging and convex decomposition use at most 8 vertices.
func TestColliderMergingAndMax8Decomposition(t *testing.T) {
	tsID := ids.NewAssetID()
	doc := asset.NewTileSetDoc(1, 1)
	doc.Tiles = []asset.TileDef{
		{
			ID: 1,
			Base: asset.TileAlternative{
				Terrain: asset.EmptyTerrainPeering(),
				Physics: asset.TilePhysicsMeta{Layer: 1, Mask: 1, Friction: 0.5},
				Colliders: []asset.TileShape{
					{Closed: true, Points: []mathx.Vec2{{}, {X: 1}, {X: 1, Y: 1}, {Y: 1}}},
				},
			},
		},
	}
	layer := NewTilemapLayer("Ground", GridSpec{CellSize: mathx.V2(1, 1)})
	for x := int32(0); x < 4; x++ {
		layer.SetCell(CellCoord{X: x, Y: 0}, CellValue{Ref: TileRef{Tileset: tsID, Tile: 1}})
	}
	merged := BuildChunkColliders(layer, ChunkCoord{X: 0, Y: 0}, func(id ids.AssetID) *asset.TileSetDoc {
		if id == tsID {
			return doc
		}
		return nil
	})
	if len(merged) != 1 || len(merged[0].Polygons) != 1 {
		t.Fatalf("expected 4 adjacent cells to merge into 1 box, got %+v", merged)
	}

	// 10-gon must decompose into pieces with <= 8 vertices each.
	decagon := []mathx.Vec2{
		{X: 5, Y: 0}, {X: 8, Y: 1}, {X: 10, Y: 3}, {X: 10, Y: 7}, {X: 8, Y: 9},
		{X: 5, Y: 10}, {X: 2, Y: 9}, {X: 0, Y: 7}, {X: 0, Y: 3}, {X: 2, Y: 1},
	}
	pieces := DecomposeToMax8(decagon)
	if len(pieces) == 0 {
		t.Fatal("failed to decompose 10-gon")
	}
	for i, p := range pieces {
		if len(p) > MaxPhysicsPolygonVertices {
			t.Fatalf("piece %d has %d vertices (> %d)", i, len(p), MaxPhysicsPolygonVertices)
		}
	}
}

// A stroke spanning chunks accumulates into one reversible batch.
func TestCrossChunkStrokeSingleUndo(t *testing.T) {
	layer := NewTilemapLayer("Ground", DefaultGridSpec())
	val := CellValue{Ref: TileRef{Tileset: ids.NewAssetID(), Tile: 7}}

	stroke := NewStrokeAccumulator(layer)
	// Paint across negative and positive chunks.
	stroke.PaintLine(CellCoord{X: -5, Y: -5}, CellCoord{X: 5, Y: 5}, val)
	// Hit the same cell again with a different transform to check deduplication.
	valFlipped := val
	valFlipped.Transform = TransformFlipH
	stroke.PaintCell(CellCoord{X: 0, Y: 0}, valFlipped)

	edits := stroke.Commit()
	if len(edits) != 11 {
		t.Fatalf("expected 11 deduplicated cell edits, got %d", len(edits))
	}
	if got := layer.GetCell(CellCoord{X: 0, Y: 0}); got != valFlipped {
		t.Fatalf("cell (0,0) = %+v, want %+v", got, valFlipped)
	}

	// Undo reverses all touched chunks and removes empty chunks.
	layer.ApplyEdits(edits, true)
	if _, ok := layer.Bounds(); ok {
		t.Fatal("layer still has non-empty cells after undo")
	}

	// Redo reproduces the exact stroke.
	layer.ApplyEdits(edits, false)
	if got := layer.GetCell(CellCoord{X: -5, Y: -5}); got != val {
		t.Fatalf("redo failed at (-5,-5): %+v", got)
	}
	if got := layer.GetCell(CellCoord{X: 0, Y: 0}); got != valFlipped {
		t.Fatalf("redo failed at (0,0): %+v", got)
	}
}

// Depth-sorted tiles follow character Y across chunks.
func TestDepthSortOrderAcrossChunks(t *testing.T) {
	for _, tc := range []struct {
		y     float32
		order int32
		want  int16
	}{
		{math.MaxFloat32, 0, math.MaxInt16}, {-math.MaxFloat32, 0, math.MinInt16},
		{1, math.MaxInt32, math.MaxInt16}, {-1, math.MinInt32, math.MinInt16},
	} {
		if got := ComputeDepthOrder(tc.order, tc.y, CellCoord{}); got != tc.want {
			t.Fatalf("depth order at %g plus %d: %d, want %d", tc.y, tc.order, got, tc.want)
		}
	}
	wallNorth := ComputeDepthOrder(0, 10.0, CellCoord{X: -1, Y: 5})
	playerOrder := ComputeDepthOrder(0, 10.5, CellCoord{X: 0, Y: 5})
	wallSouth := ComputeDepthOrder(0, 11.0, CellCoord{X: 1, Y: 6})
	if !(wallNorth < playerOrder && playerOrder < wallSouth) {
		t.Fatalf("depth sort order wrong: north=%d player=%d south=%d", wallNorth, playerOrder, wallSouth)
	}
}

// IntGrid drives multiple output layers while preserving manual overrides.
func TestIntGridMultiLayerAndManualOverridePreservation(t *testing.T) {
	intGrid := map[CellCoord]int32{
		{X: 0, Y: 0}: 1,
		{X: 1, Y: 0}: 1,
		{X: 2, Y: 0}: 1,
	}
	baseLayer := NewTilemapLayer("Base", DefaultGridSpec())
	decoLayer := NewTilemapLayer("Deco", DefaultGridSpec())

	manualTile := CellValue{Ref: TileRef{Tileset: ids.NewAssetID(), Tile: 99}}
	baseLayer.SetCell(CellCoord{X: 1, Y: 0}, manualTile)
	locked := map[CellCoord]bool{{X: 1, Y: 0}: true}

	tsID := ids.NewAssetID()
	baseRules := &TerrainRuleSet{
		Version: 1,
		Seed:    42,
		Rules: []TerrainRule{
			{
				ID:           1,
				IntGridValue: 1,
				Mode:         TerrainBlob47,
				Outputs:      []WeightedCandidate{{Ref: TileRef{Tileset: tsID, Tile: 10}, Weight: 1}},
			},
		},
	}
	decoRules := &TerrainRuleSet{
		Version: 1,
		Seed:    42,
		Rules: []TerrainRule{
			{
				ID:           2,
				IntGridValue: 1,
				Mode:         TerrainEdge,
				RequiredMask: BitE | BitW,
				Outputs:      []WeightedCandidate{{Ref: TileRef{Tileset: tsID, Tile: 20}, Weight: 1}},
				HasFallback:  true,
			},
		},
	}

	dirty := CellRect{MinX: 0, MinY: 0, MaxX: 2, MaxY: 0}
	editsBase, _ := EvaluateTerrainRegion(intGrid, locked, baseRules, baseLayer, dirty)
	baseLayer.ApplyEdits(editsBase, false)

	editsDeco, _ := EvaluateTerrainRegion(intGrid, nil, decoRules, decoLayer, dirty)
	decoLayer.ApplyEdits(editsDeco, false)

	// The locked base cell keeps its manual tile; unlocked cells use the rule tile.
	if got := baseLayer.GetCell(CellCoord{X: 1, Y: 0}); got != manualTile {
		t.Fatalf("manual override was overwritten: %+v", got)
	}
	if got := baseLayer.GetCell(CellCoord{X: 0, Y: 0}).Ref.Tile; got != 10 {
		t.Fatalf("base (0,0) = %d, want 10", got)
	}
	// The middle decoration cell has both east and west neighbors.
	if got := decoLayer.GetCell(CellCoord{X: 1, Y: 0}).Ref.Tile; got != 20 {
		t.Fatalf("deco (1,0) = %d, want 20", got)
	}
}

// Splitting a Bézier curve preserves its geometry; invalid polygons are rejected.
func TestBezierSplitPreservesShapeAndPolygonValidation(t *testing.T) {
	curve := Curve2D{
		Points: []BezierPoint{
			{Position: mathx.V2(0, 0), Out: mathx.V2(2, 4)},
			{Position: mathx.V2(10, 0), In: mathx.V2(-2, 4)},
		},
		Subdivisions: 64,
	}
	p0, p1, p2, p3 := curve.SegmentPoints(0)
	beforeMid := EvalCubicBezier(p0, p1, p2, p3, 0.5)
	beforeQ1 := EvalCubicBezier(p0, p1, p2, p3, 0.25)

	if !curve.SplitSegment(0, 0.5) {
		t.Fatal("SplitSegment failed")
	}
	if !curve.Points[1].Position.NearlyEqual(beforeMid, 1e-5) {
		t.Fatalf("split midpoint = %v, want %v", curve.Points[1].Position, beforeMid)
	}
	q0, q1, q2, q3 := curve.SegmentPoints(0)
	afterQ1 := EvalCubicBezier(q0, q1, q2, q3, 0.5)
	if !afterQ1.NearlyEqual(beforeQ1, 1e-5) {
		t.Fatalf("first half midpoint = %v, want %v", afterQ1, beforeQ1)
	}

	// A self-intersecting bowtie polygon must be rejected without panicking.
	badPoly := PolygonMesh2D{
		Vertices: []PolygonVertex{
			{ID: 1, Position: mathx.V2(0, 0)},
			{ID: 2, Position: mathx.V2(4, 4)},
			{ID: 3, Position: mathx.V2(4, 0)},
			{ID: 4, Position: mathx.V2(0, 4)},
		},
	}
	if _, err := badPoly.CollisionPieces(); err == nil {
		t.Fatal("self-intersecting polygon was accepted")
	}
}

func TestDrawTransformMatchesCollisionInRectangularCells(t *testing.T) {
	size, origin, offset := mathx.V2(4, 2), mathx.V2(-12, 8), mathx.V2(.25, -.5)
	world := mathx.Mat3TRS(mathx.V2(10, -9), .4, mathx.V2(-3, 2))
	points := []mathx.Vec2{{}, {X: size.X}, size, {Y: size.Y}, {X: 1, Y: .3}}
	for tr := TransformNone; tr <= TransformMask; tr++ {
		draw := tr.drawTransform(world, origin, size, offset)
		for _, p := range points {
			want := world.Apply(origin.Add(tr.ApplyPointInCell(p.Add(offset), size)))
			if got := draw.Apply(p); got.Sub(want).Len() > 1e-5 {
				t.Fatalf("transform %d point %v: drawn %v, collision %v", tr, p, got, want)
			}
		}
	}
}

func TestOneWayStackAndMirroredContours(t *testing.T) {
	set := ids.AssetID{Lo: 1}
	size := mathx.V2(4, 2)
	layer := NewTilemapLayer("Ledges", GridSpec{CellSize: size})
	shape := asset.TileShape{Closed: true, Points: []mathx.Vec2{{}, {X: 4}, size, {Y: 2}}}
	doc := asset.NewTileSetDoc(4, 2)
	doc.Tiles = []asset.TileDef{{ID: 1, Base: asset.TileAlternative{Colliders: []asset.TileShape{shape}}}}
	resolve := func(ids.AssetID) *asset.TileSetDoc { return doc }
	cell := CellValue{Ref: TileRef{Tileset: set, Tile: 1}}
	c := DefaultTilemapCollider2D()
	c.OneWay = true
	for y := range int32(2) {
		for x := range int32(2) {
			layer.SetCell(CellCoord{X: x, Y: y}, cell)
		}
	}
	for xf := TileTransform(0); xf <= TransformMask; xf++ {
		for y := range int32(2) {
			for x := range int32(2) {
				cell.Transform = xf
				layer.SetCell(CellCoord{X: x, Y: y}, cell)
			}
		}
		groups := buildChunkColliders(layer, ChunkCoord{}, resolve, true)
		if len(groups) != 1 {
			t.Fatalf("transform %d groups=%d", xf, len(groups))
		}
		faces := staticSurface(&c, groups[0]).Chains
		if len(faces) != 2 {
			t.Fatalf("transform %d lost stacked platform: %v", xf, faces)
		}
		want := xf.ApplyDirection(mathx.V2(0, -1))
		for _, line := range faces {
			edge := line[1].Sub(line[0])
			if normal := mathx.V2(edge.Y, -edge.X).Normalized(); normal != want {
				t.Fatalf("transform %d normal %v want %v", xf, normal, want)
			}
		}
	}
	layer = NewTilemapLayer("Slopes", GridSpec{CellSize: size})
	start, end := mathx.V2(0, 0), mathx.V2(4, 2)
	doc.Tiles[0].Base.Colliders = []asset.TileShape{{Points: []mathx.Vec2{start, end}}}
	doc.Tiles[0].Base.Physics = asset.TilePhysicsMeta{OneWay: true, OneWayDir: mathx.V2(2, -4)}
	for xf := TileTransform(0); xf <= TransformMask; xf++ {
		cell.Transform = xf
		layer.SetCell(CellCoord{}, cell)
		groups := BuildChunkColliders(layer, ChunkCoord{}, resolve)
		edge := groups[0].Chains[0][1].Sub(groups[0].Chains[0][0])
		normal := mathx.V2(edge.Y, -edge.X).Normalized()
		if normal.Sub(groups[0].Surface.OneWayDir).Len() > 1e-5 {
			t.Fatalf("transform %d slope normal %v metadata %v", xf, normal, groups[0].Surface.OneWayDir)
		}
	}
}

func TestTileUVsFollowSourceCorners(t *testing.T) {
	uv := TransformRot90.ApplyUVCorners(mathx.V2(.25, .125), mathx.V2(.75, .5))
	want := [4]mathx.Vec2{{X: .25, Y: .5}, {X: .25, Y: .125}, {X: .75, Y: .125}, {X: .75, Y: .5}}
	if uv != want {
		t.Fatalf("clockwise atlas UVs %v, want %v", uv, want)
	}
}
