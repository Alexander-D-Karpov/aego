package tiles

import (
	"slices"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/physics2d"
	"go.akarpov.ru/aego/contracts/shapes2d"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/scene"
)

func TestStaticTilesPublishImmutableDirtyChunks(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, New()); err != nil {
		t.Fatal(err)
	}
	id := ids.AssetID{Lo: 123}
	doc := asset.NewTileSetDoc(1, 1)
	doc.Tiles = []asset.TileDef{{ID: 1, Base: asset.TileAlternative{Colliders: []asset.TileShape{{Closed: true, Points: []mathx.Vec2{{}, {X: 1}, {X: 1, Y: 1}, {Y: 1}}}}}}}
	sc := scene.New(types, &extractTileResolver{docs: map[ids.AssetID]*asset.TileSetDoc{id: doc}}, scene.Options{})
	owner := sc.Create(sc.Root(), "Stone")
	tm := scene.Add[Tilemap2D](sc, owner)
	*tm = DefaultTilemap2D()
	c := scene.Add[TilemapCollider2D](sc, owner)
	*c = DefaultTilemapCollider2D()
	c.Layer, c.Mask, c.Friction, c.Restitution = 4, 32, 0.8, 0.2
	sc.Flush()
	sc.UpdateTransforms()
	tm, _ = scene.Get[Tilemap2D](sc, owner)
	c, _ = scene.Get[TilemapCollider2D](sc, owner)
	cell := CellValue{Ref: TileRef{Tileset: id, Tile: 1}}
	layer := tm.LayerState()
	for _, x := range []int32{-1, 0} {
		layer.SetCell(CellCoord{X: x}, cell)
	}
	src := staticTiles{scene: sc, cache: make(map[physics2d.StaticChunkID]*staticTileEntry)}
	collect := func() map[int32]*physics2d.StaticChunk {
		out := make(map[int32]*physics2d.StaticChunk)
		src.VisitStaticChunks(func(chunk *physics2d.StaticChunk) { out[chunk.ID.X] = chunk })
		return out
	}
	before := collect()
	if len(before) != 2 || len(before[-1].Groups) != 1 {
		t.Fatalf("unexpected chunks %v", before)
	}
	g := before[-1].Groups[0]
	if g.Layer != 4 || g.Mask != 32 || g.Friction != 0.8 || g.Restitution != 0.2 || len(g.Polygons) != 1 {
		t.Fatalf("unexpected surface %+v", g)
	}
	layer.SetCell(CellCoord{X: 1}, cell)
	after := collect()
	if after[-1] != before[-1] || after[0] == before[0] || len(before[0].Groups[0].Polygons[0]) != 4 {
		t.Fatal("dirty chunk publication or snapshot ownership")
	}
	tm.ChunkData = "invalid!"
	retained := collect()
	if retained[0] != after[0] || retained[-1] != after[-1] {
		t.Fatal("invalid replacement discarded a committed collider")
	}
	tm.ChunkData = ""
	c.OneWay = true
	platform := collect()[-1].Groups[0]
	if len(platform.Polygons) != 0 || len(platform.Chains) != 1 || platform.Chains[0][0].Y != 0 || platform.Chains[0][1].Y != 0 {
		t.Fatalf("expected top edge, got %+v", platform)
	}
	c.Enabled = false
	if len(collect()) != 0 || len(src.cache) != 0 {
		t.Fatal("disabled collider retained tiles")
	}
}

func TestTileOcclusionFollowsTransformsAndIndependentToggle(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, New()); err != nil {
		t.Fatal(err)
	}
	id := ids.AssetID{Lo: 123}
	doc := asset.NewTileSetDoc(1, 1)
	doc.Tiles = []asset.TileDef{{ID: 1, Base: asset.TileAlternative{Occluders: []asset.TileShape{{Closed: true, Points: []mathx.Vec2{{}, {X: 0.8}, {Y: 0.4}}}}}}}
	sc := scene.New(types, &extractTileResolver{docs: map[ids.AssetID]*asset.TileSetDoc{id: doc}}, scene.Options{})
	owner := sc.Create(sc.Root(), "Wall")
	*scene.Add[Tilemap2D](sc, owner) = DefaultTilemap2D()
	*scene.Add[TilemapCollider2D](sc, owner) = DefaultTilemapCollider2D()
	sc.Flush()
	sc.UpdateTransforms()
	tm, _ := scene.Get[Tilemap2D](sc, owner)
	c, _ := scene.Get[TilemapCollider2D](sc, owner)
	c.Enabled = false
	cell := CellCoord{X: -1, Y: 1}
	cv := CellValue{Ref: TileRef{Tileset: id, Tile: 1}}
	layer := tm.LayerState()
	layer.SetCell(cell, cv)
	source := tileOcclusion{scene: sc, chunks: make(map[shadowChunkKey]*shadowChunk)}
	var identity shapes2d.ID
	var points []mathx.Vec2
	visit := func() {
		points = nil
		_, err := source.VisitOccluders(func(ids.NodeID) bool { return true }, func(id shapes2d.ID, ref ids.NodeID, shape []mathx.Vec2, closed bool) bool {
			if ref != sc.ID(owner) || !closed {
				t.Fatal("unexpected shadow owner or contour")
			}
			if identity != (shapes2d.ID{}) && id != identity {
				t.Fatal("local edit changed caster ID")
			}
			identity = id
			points = shape
			return true
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	visit()
	if points != nil {
		t.Fatal("shadow present with UseOccluders off")
	}
	c.UseOccluders = true
	visit()
	if len(points) != 3 || points[0] != (mathx.Vec2{X: -1, Y: 1}) {
		t.Fatalf("unexpected tile-local contour: %v", points)
	}
	before := slices.Clone(points)
	cv.Transform = 1
	layer.SetCell(cell, cv)
	visit()
	if slices.Equal(before, points) {
		t.Fatal("unchanged shadow after tile transform")
	}
	layer.SetCell(cell, CellValue{})
	visit()
	if points != nil || len(source.chunks) != 0 {
		t.Fatal("cleared shadow retained")
	}
}

func TestEditedRampUpdatesNeighborGhostAcrossChunkBoundary(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, New()); err != nil {
		t.Fatal(err)
	}
	id := ids.AssetID{Lo: 123}
	doc := asset.NewTileSetDoc(1, 1)
	for i, height := range []float32{0, .5, 1} {
		doc.Tiles = append(doc.Tiles, asset.TileDef{ID: asset.TileID(i + 1), Base: asset.TileAlternative{
			Physics:   asset.TilePhysicsMeta{OneWay: true},
			Colliders: []asset.TileShape{{Points: []mathx.Vec2{{}, {X: 1, Y: height}}}},
		}})
	}
	sc := scene.New(types, &extractTileResolver{docs: map[ids.AssetID]*asset.TileSetDoc{id: doc}}, scene.Options{})
	h := sc.Create(sc.Root(), "Ramp")
	*scene.Add[Tilemap2D](sc, h) = DefaultTilemap2D()
	*scene.Add[TilemapCollider2D](sc, h) = DefaultTilemapCollider2D()
	sc.Flush()
	sc.UpdateTransforms()
	tm, _ := scene.Get[Tilemap2D](sc, h)
	l := tm.LayerState()
	src := staticTiles{scene: sc, cache: make(map[physics2d.StaticChunkID]*staticTileEntry)}
	at := func(x int32, tile asset.TileID) {
		l.SetCell(CellCoord{X: x}, CellValue{Ref: TileRef{Tileset: id, Tile: tile}})
	}
	at(-1, 1)
	at(0, 2)
	collect := func() (left, right *physics2d.StaticChunk) {
		src.VisitStaticChunks(func(c *physics2d.StaticChunk) {
			switch c.ID.X {
			case -1:
				left = c
			case 0:
				right = c
			}
		})
		return
	}
	left, right := collect()
	prev, next := right.Groups[0].ChainNeighbors[0], left.Groups[0].ChainNeighbors[0]
	if !prev.HasPrev || prev.Prev != mathx.V2(-1, 0) || !next.HasNext || next.Next != mathx.V2(1, .5) {
		t.Fatal(prev, next)
	}
	sameLeft, sameRight := collect()
	if sameLeft != left || sameRight != right {
		t.Fatal("unchanged ramps were rebuilt")
	}
	at(0, 3)
	newLeft, _ := collect()
	if newLeft == left || newLeft.Groups[0].ChainNeighbors[0].Next != mathx.V2(1, 1) || left.Groups[0].ChainNeighbors[0] != next {
		t.Fatal("edit did not replace only the live seam")
	}
	l.SetCell(CellCoord{}, CellValue{})
	emptyLeft, _ := collect()
	if len(emptyLeft.Groups[0].ChainNeighbors) != 0 {
		t.Fatal("removed ramp retained a ghost vertex")
	}
}
