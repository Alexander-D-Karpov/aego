package tiles

import (
	"slices"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/shapes2d"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

func TestCorruptChunksRejectShapeAndScriptEdits(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, New()); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	s := scene.New(types, nil, scene.Options{})
	node := s.Create(s.Root(), "Map")
	tm := scene.Add[Tilemap2D](s, node)
	*tm = DefaultTilemap2D()
	tm.Tileset.ID = ids.AssetID{Lo: 1}
	*scene.Add[TilemapCollider2D](s, node) = DefaultTilemapCollider2D()
	tm.ChunkData = "AQ=="
	s.Flush()
	s.UpdateTransforms()
	tm, _ = scene.Get[Tilemap2D](s, node)
	var buffer shapes2d.Buffer
	provider := tileShapeProvider{scene: s}
	if err := provider.Append(s.ID(node), NameTilemapCollider, &buffer); err == nil || len(buffer.Contours) != 0 {
		t.Fatal("invalid chunks were accepted by the shape provider")
	}
	registry := bind.New()
	installScripts(registry.Module(ScriptModule))
	if err := registry.Freeze(); err != nil {
		t.Fatal(err)
	}
	fn, ok := registry.Resolve(bytecode.HostImport{Module: ScriptModule, Name: "SetCell", Sig: abi.Sig(
		abi.T(abi.Void), abi.T(abi.NodeRef), abi.T(abi.Int), abi.T(abi.Int), abi.T(abi.Int), abi.T(abi.Int),
	)})
	if !ok {
		t.Fatal("SetCell binding was not registered")
	}
	machine := vm.New(vm.Options{})
	machine.Env = &bind.Ctx{Scene: s}
	args := []vm.Value{bind.NodeValue(node), vm.Int(1), vm.Int(2), vm.Int(3), vm.Int(0)}
	if err := fn(machine, args); err == nil {
		t.Fatal("SetCell accepted invalid chunks")
	}
	if tm.ChunkData != "AQ==" {
		t.Fatal("failed script edit overwrote the original chunks")
	}
	tm.ChunkData = ""
	if err := fn(machine, args); err != nil {
		t.Fatalf("SetCell rejected repaired chunks: %v", err)
	}
	if got := tm.LayerState().GetCell(CellCoord{X: 1, Y: 2}); got.Ref.Tile != 3 || tm.ChunkData == "" {
		t.Fatalf("valid script edit was not committed: %+v", got)
	}
	before := tm.ChunkData
	for _, invalid := range []struct {
		argument int
		value    int64
	}{
		{1, 1<<32 + 1}, {2, -1<<32 + 2}, {3, 1<<32 + 1}, {4, 1 << 16}, {3, -1},
	} {
		bad := append([]vm.Value(nil), args...)
		bad[invalid.argument] = vm.Int(invalid.value)
		if err := fn(machine, bad); err == nil || tm.ChunkData != before {
			t.Fatalf("invalid argument %+v changed the tilemap or failed to report an error", invalid)
		}
	}

}

func TestTileShapeProviderPreservesDiamondAndOpenChain(t *testing.T) {
	id := ids.AssetID{Lo: 1}
	doc := asset.NewTileSetDoc(1, 1)
	diamond := []mathx.Vec2{{X: .5}, {X: 1, Y: .5}, {X: .5, Y: 1}, {Y: .5}}
	chain := []mathx.Vec2{{}, {X: .25, Y: .5}, {X: 1}}
	doc.Tiles = []asset.TileDef{
		{ID: 1, Base: asset.TileAlternative{Colliders: []asset.TileShape{{Closed: true, Points: diamond}}}},
		{ID: 2, Base: asset.TileAlternative{Colliders: []asset.TileShape{{Points: chain}}}},
	}
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, New()); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	s := scene.New(types, &extractTileResolver{docs: map[ids.AssetID]*asset.TileSetDoc{id: doc}}, scene.Options{})
	node := s.Create(s.Root(), "Edges")
	tm := scene.Add[Tilemap2D](s, node)
	*tm = DefaultTilemap2D()
	layer := tm.LayerState()
	layer.SetCell(CellCoord{}, CellValue{Ref: TileRef{Tileset: id, Tile: 1}})
	layer.SetCell(CellCoord{X: 1}, CellValue{Ref: TileRef{Tileset: id, Tile: 2}, Transform: TransformFlipH})
	*scene.Add[TilemapCollider2D](s, node) = DefaultTilemapCollider2D()
	s.Flush()
	s.UpdateTransforms()
	provider := tileShapeProvider{scene: s}
	var buf shapes2d.Buffer
	if err := provider.Append(s.ID(node), NameTilemapCollider, &buf); err != nil || len(buf.Contours) != 2 {
		t.Fatalf("expected two contours: %+v, %v", buf.Contours, err)
	}
	if !buf.Contours[0].Closed || !slices.Equal(buf.Vertices(buf.Contours[0]), diamond) {
		t.Fatalf("diamond geometry changed: %v", buf.Vertices(buf.Contours[0]))
	}
	want := []mathx.Vec2{{X: 2}, {X: 1.75, Y: .5}, {X: 1}}
	if buf.Contours[1].Closed || !slices.Equal(buf.Vertices(buf.Contours[1]), want) {
		t.Fatalf("open edge geometry changed: %v", buf.Vertices(buf.Contours[1]))
	}
	buf.Limits.Contours = 3
	if err := provider.Append(s.ID(node), NameTilemapCollider, &buf); err != shapes2d.ErrBudget || len(buf.Contours) != 2 || len(buf.Points) != 7 {
		t.Fatalf("budget failure left partial geometry: %+v, %v", buf, err)
	}
	buf.Reset()
	collider, _ := scene.Get[TilemapCollider2D](s, node)
	collider.Enabled = false
	if err := provider.Append(s.ID(node), NameTilemapCollider, &buf); err != nil || len(buf.Contours) != 0 {
		t.Fatalf("disabled collider still provides geometry: %+v, %v", buf, err)
	}
}

func TestAuthoredContourRevisionTracksLocalEdits(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, New()); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	sc := scene.New(types, nil, scene.Options{})
	n := sc.Create(sc.Root(), "Geometry")
	*scene.Add[PolygonMesh2D](sc, n) = DefaultPolygonMesh2D()
	*scene.Add[SplineMesh2D](sc, n) = DefaultSplineMesh2D()
	sc.Flush()
	sc.UpdateTransforms()
	polygon, _ := scene.Get[PolygonMesh2D](sc, n)
	spline, _ := scene.Get[SplineMesh2D](sc, n)
	p := tileShapeProvider{scene: sc}
	var all shapes2d.Buffer
	if err := p.Append(sc.ID(n), "", &all); err != nil || len(all.Contours) < 2 || all.Contours[0].Key != NamePolygonMesh || all.Contours[1].Key != NameSplineMesh {
		t.Fatalf("all shapes: %v, %v", all.Contours, err)
	}
	all.Reset()
	polygon.GenerateCollision = false
	if err := p.Append(sc.ID(n), "", &all); err != nil || len(all.Contours) == 0 || all.Contours[0].Key != NameSplineMesh {
		t.Fatalf("disabled polygon hid the spline: %v, %v", all.Contours, err)
	}
	polygon.GenerateCollision = true
	all.Reset()
	all.Limits.Contours = 1
	if err := p.Append(sc.ID(n), "", &all); err != shapes2d.ErrBudget || len(all.Contours) != 0 || len(all.Points) != 0 {
		t.Fatalf("partial multi-shape result: %v, %v", all, err)
	}
	check := func(key string) (uint64, mathx.Vec2) {
		t.Helper()
		var b shapes2d.Buffer
		if err := p.Append(sc.ID(n), key, &b); err != nil || len(b.Contours) == 0 {
			t.Fatalf("%s: %v, %v", key, b, err)
		}
		c := b.Contours[0]
		return c.Revision, b.Vertices(c)[0]
	}
	polyRev, _ := check(NamePolygonMesh)
	splineRev, _ := check(NameSplineMesh)
	sc.SetPosition(n, mathx.V2(50, -10))
	sc.UpdateTransforms()
	polygon.NextVertexID++
	if rev, _ := check(NamePolygonMesh); rev != polyRev {
		t.Fatal("presentation or next unused vertex changed polygon revision")
	}
	if rev, _ := check(NameSplineMesh); rev != splineRev {
		t.Fatal("presentation changed spline revision")
	}
	polygon.Vertices[0].Position.X -= 1
	if rev, _ := check(NamePolygonMesh); rev == polyRev {
		t.Fatal("moved polygon vertex kept old revision")
	}
	spline.Width *= 2
	widthRev, pt := check(NameSplineMesh)
	if widthRev == splineRev {
		t.Fatal("wider strip kept old revision")
	}
	spline.Curve.Points[0].Position.X -= 1
	rev, edited := check(NameSplineMesh)
	if rev == widthRev || edited == pt {
		t.Fatal("edited control point left stale collision geometry")
	}
}
