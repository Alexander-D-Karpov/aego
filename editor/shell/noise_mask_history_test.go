package shell

import (
	"maps"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/noise"
	editorctx "go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/selection"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	noisemod "go.akarpov.ru/aego/modules/noise"
	"go.akarpov.ru/aego/modules/render2d"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/vfs/pakfs"
)

func TestNoiseMaskSceneHistoryAndReopen(t *testing.T) {
	bakeNoiseScene(t, t.TempDir(), ids.NewAssetID(), ids.NewAssetID())
}

func bakeNoiseScene(t *testing.T, sceneDir string, profile, tileset ids.AssetID) (*scene.Types, map[tiles.CellCoord]int32) {
	t.Helper()
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = module.Load(types, nil, tiles.New(), noisemod.Module{}, render2d.New()); err != nil {
		t.Fatal(err)
	}
	if err = types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	m := document.NewManager(document.Options{Root: sceneDir, Types: types})
	sc := scene.New(types, nil, scene.Options{})
	a := &App{ctx: &editorctx.Editor{Docs: m, Selection: selection.New()}}
	d := m.New("basin.aescene", sc)
	camera := sc.Create(sc.Root(), "Camera")
	sceneCamera := scene.Add[render2d.Camera2D](sc, camera)
	*sceneCamera = render2d.DefaultCamera2D()
	sceneCamera.Zoom = 16
	sc.SetPosition(camera, mathx.V2(-40, 0))
	h := sc.Create(sc.Root(), "Basin")
	tm := scene.Add[tiles.Tilemap2D](sc, h)
	*tm = tiles.DefaultTilemap2D()
	scene.Add[tiles.Tilemap2D](sc, sc.Create(sc.Root(), "Decorations"))
	if _, _, apply := a.noiseMaskTarget(profile); apply != nil {
		t.Fatal("ambiguous target")
	}
	a.ctx.Selection.Set(selection.Item{Doc: d.ID, Node: sc.ID(h)})
	label, _, apply := a.noiseMaskTarget(profile)
	if apply == nil || label != "basin / Basin" {
		t.Fatal(label)
	}
	v := noisePreview{zoom: 16, panX: -40, thresholds: &tiles.ElevationThresholds{Water: .44, Mountain: .53}}
	c := noise.Default()
	c.Seed = -9007199254740993
	for range noisePreviewSide / noisePreviewRows {
		v.advance(c)
	}
	if v.err != nil {
		t.Fatal(v.err)
	}
	values := v.visibleMask()
	tm.Tileset.ID = tileset
	tm.TerrainPatterns = []tiles.TerrainPattern{{Value: 9, Tile: 9}}
	if err := apply(profile, v.visibleRecipe(), values); err == nil || tm.IntGridData != "" || tm.ChunkData != "" || tm.NoiseRecipe != "" || len(tm.IntGridMap()) != 0 {
		t.Fatal("missing pattern published a partial bake")
	}
	for value := int32(1); value <= 3; value++ {
		tm.TerrainPatterns = append(tm.TerrainPatterns, tiles.TerrainPattern{Value: value, Tile: int64(value)})
	}
	if err := apply(profile, v.visibleRecipe(), values); err != nil {
		t.Fatal(err)
	}
	chunks := tm.ChunkData
	if chunks == "" || tm.TerrainBakeData == "" {
		t.Fatal("missing visual terrain or its ownership")
	}
	grid, owned := tm.IntGridData, tm.NoiseBakeData
	if grid == "" || owned != grid {
		t.Fatal("missing baked mask")
	}
	if err := apply(profile, v.visibleRecipe(), values); err == nil {
		t.Fatal("an old target revision was accepted after bake")
	}
	_, _, apply = a.noiseMaskTarget(profile)
	if err := apply(profile, v.visibleRecipe(), values); err != nil {
		t.Fatal(err)
	}
	if err := d.History.Undo(); err != nil || tm.IntGridData != "" || tm.NoiseBakeData != "" || tm.NoiseRecipe != "" || tm.ChunkData != "" || tm.TerrainBakeData != "" || !tm.NoiseProfile.IsZero() {
		t.Fatalf("single undo: %v", err)
	}
	if err := d.History.Redo(); err != nil || tm.IntGridData != grid || tm.NoiseBakeData != owned || tm.ChunkData != chunks {
		t.Fatalf("redo: %v", err)
	}
	if err := m.Save(d.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(d.ID, false); err != nil {
		t.Fatal(err)
	}
	d, err = m.Open("basin.aescene")
	if err != nil {
		t.Fatal(err)
	}
	loaded, ok := scene.Get[tiles.Tilemap2D](d.Scene(), d.Scene().Find(d.Scene().Root(), "Basin"))
	if !ok || loaded.IntGridData != grid || loaded.NoiseBakeData != owned || loaded.NoiseProfile.ID != profile || loaded.ChunkData != chunks {
		t.Fatal("reopen lost mask or ownership")
	}
	node, err := aetext.Parse(sceneio.Save(d.Scene()), "basin.aescene")
	if err != nil {
		t.Fatal(err)
	}
	binary, err := pakfs.Build([]pakfs.InputFile{{Path: "basin.aesc", AssetID: ids.NewAssetID(), Kind: asset.ArtScene, Codec: pakfs.CodecFlate, Data: sceneio.EncodeAESC(node)}})
	if err != nil {
		t.Fatal(err)
	}
	pak, err := pakfs.OpenBytes(binary)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := pak.ReadEntry("basin.aesc")
	if err != nil {
		t.Fatal(err)
	}
	packed, report, err := sceneio.Load(prepared, "basin.aesc", types, nil, sceneio.LoadOptions{KeepIDs: true})
	if err != nil || len(report.Warnings) > 0 {
		t.Fatalf("load packed scene: %v %+v", err, report)
	}
	loaded, ok = scene.Get[tiles.Tilemap2D](packed, packed.Find(packed.Root(), "Basin"))
	if !ok || loaded.NoiseProfile.ID != profile || loaded.ChunkData != chunks {
		t.Fatal("packed scene lost the profile or baked geometry")
	}
	recipe, err := tiles.DecodeElevationRecipe(loaded.NoiseRecipe)
	if err != nil || recipe.Config != c || recipe.Thresholds != *v.thresholds {
		t.Fatalf("reopened recipe %v: %v", recipe, err)
	}
	regenerated, err := recipe.Generate(t.Context())
	if err != nil || !maps.Equal(regenerated, values) {
		t.Fatal("reopened recipe generated a different mask", err)
	}
	for cell, class := range regenerated {
		if got := loaded.LayerState().GetCell(cell).Ref; got.Tileset != loaded.Tileset.ID || int32(got.Tile) != class {
			t.Fatalf("reopened tile at %v: %+v, want %d", cell, got, class)
		}
	}
	return types, values
}

func TestTerrainLineHistoryAcrossNegativeChunkBoundary(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = module.Load(types, nil, tiles.New()); err != nil {
		t.Fatal(err)
	}
	if err = types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	m := document.NewManager(document.Options{Root: t.TempDir(), Types: types})
	sc := scene.New(types, nil, scene.Options{})
	a := &App{ctx: &editorctx.Editor{Docs: m, Selection: selection.New()}}
	d := m.New("terrain.aescene", sc)
	h := sc.Create(sc.Root(), "Ground")
	tm := scene.Add[tiles.Tilemap2D](sc, h)
	*tm = tiles.DefaultTilemap2D()
	tm.Tileset.ID = ids.NewAssetID()
	tm.TerrainPatterns = []tiles.TerrainPattern{{Value: 1, Required: int32(tiles.BitE), Tile: 2}, {Value: 1, Tile: 1}}
	a.ctx.Selection.Set(selection.Item{Doc: d.ID, Node: sc.ID(h)})
	paint := a.newNavigationPanel().Deps.PaintTerrain
	if err := paint(-33, 2, -33, 2, 1); err != nil {
		t.Fatal(err)
	}
	left := tiles.CellCoord{X: -33, Y: 2}
	right := tiles.CellCoord{X: -32, Y: 2}
	before := tm.TerrainBakeData
	if tm.LayerState().GetCell(left).Ref.Tile != 1 {
		t.Fatal("wrong initial terrain")
	}
	if err := paint(-32, 2, -31, 2, 1); err != nil {
		t.Fatal(err)
	}
	after := tm.TerrainBakeData
	if tm.LayerState().GetCell(left).Ref.Tile != 2 || tm.LayerState().GetCell(right).Ref.Tile != 2 || before == after {
		t.Fatal("neighbor in adjacent chunk was not rebuilt")
	}
	if err := paint(-32, 2, -31, 2, 1); err != nil {
		t.Fatal(err)
	}
	if err := d.History.Undo(); err != nil || tm.TerrainBakeData != before || tm.IntGridMap()[right] != 0 || tm.LayerState().GetCell(left).Ref.Tile != 1 {
		t.Fatalf("undo stroke: %v", err)
	}
	if err := d.History.Redo(); err != nil || tm.TerrainBakeData != after || tm.IntGridMap()[right] != 1 || tm.LayerState().GetCell(left).Ref.Tile != 2 {
		t.Fatalf("redo stroke: %v", err)
	}
	if err := paint(-32, 2, -31, 2, 0); err != nil || tm.TerrainBakeData != before || !tm.LayerState().GetCell(right).IsEmpty() {
		t.Fatalf("erase: %v", err)
	}
}
