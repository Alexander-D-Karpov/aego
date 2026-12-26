//go:build !aego_runtime

package tiles

import (
	"testing"

	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/mutate"
	"go.akarpov.ru/aego/scene/sceneio"
)

func TestDocumentedTerrainBake(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = module.Load(types, nil, New()); err != nil {
		t.Fatal(err)
	}
	if err = types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	data, err := docFiles.ReadFile("res/docs/diagnostics/TIL003.aescene")
	if err != nil {
		t.Fatal(err)
	}
	s, report, err := sceneio.Load(data, "TIL003.aescene", types, nil, sceneio.LoadOptions{KeepIDs: true})
	if err != nil || len(report.Warnings) != 0 {
		t.Fatalf("%v %+v", err, report)
	}
	h := s.Find(s.Root(), "Tilemap")
	tm, ok := scene.Get[Tilemap2D](s, h)
	if !ok {
		t.Fatal("missing tile layer")
	}
	if ds := module.ValidateScene(s, nil); len(ds) != 1 || ds[0].Code != CodeMissingTerrain {
		t.Fatalf("diagnostics %+v", ds)
	}
	cell := CellCoord{X: -1, Y: 4}
	if _, err = PrepareTerrainBake(tm); err == nil || tm.ChunkData != "" {
		t.Fatal("missing pattern changed the layer")
	}
	tm.TerrainPatterns[0].Value = 7
	if ds := module.ValidateScene(s, nil); len(ds) != 0 {
		t.Fatalf("valid fallback: %+v", ds)
	}
	dataBefore := tm.ChunkData
	encoded, err := PrepareTerrainBake(tm)
	if err != nil || tm.ChunkData != dataBefore {
		t.Fatalf("prepare %v", err)
	}
	doc := mutate.Wrap(s, "baked.aescene", false, mutate.Env{Types: types})
	tx := mutate.Tx{Ops: []mutate.Op{mutate.TilemapChunkSet("#"+s.ID(h).String(), NameTilemap+".chunkData", encoded)}}
	res, err := doc.Apply(tx)
	if err != nil {
		t.Fatal(err)
	}
	if got := tm.LayerState().GetCell(cell).Ref.Tile; got != 1 {
		t.Fatalf("tile %d", got)
	}
	if again, err := PrepareTerrainBake(tm); err != nil || again != encoded {
		t.Fatalf("repeat: %v", err)
	}
	if _, err := doc.Apply(res.Inverse); err != nil || !tm.LayerState().GetCell(cell).IsEmpty() {
		t.Fatalf("undo %v", err)
	}
	if _, err := doc.Apply(res.Redo); err != nil {
		t.Fatal(err)
	}
	loaded, report, err := sceneio.Load(doc.Bytes(), "baked.aescene", types, nil, sceneio.LoadOptions{KeepIDs: true})
	if err != nil || len(report.Warnings) != 0 {
		t.Fatalf("reopen %v %+v", err, report)
	}
	lm, _ := scene.Get[Tilemap2D](loaded, loaded.Handle(s.ID(h)))
	if lm.LayerState().GetCell(cell).Ref.Tile != 1 || len(lm.TerrainPatterns) != 1 || lm.TerrainPatterns[0].Value != 7 {
		t.Fatal("lost baked tile or rule")
	}
	lm.TerrainPatterns[0].Tile = 2
	if _, err := PrepareTerrainBake(lm); err == nil || lm.ChunkData != encoded {
		t.Fatal("overwrote a conflicting tile")
	}
	lm.LockedMap()[cell] = true
	if again, err := PrepareTerrainBake(lm); err != nil || again != encoded {
		t.Fatalf("locked override: %v", err)
	}
}

func TestRegenerateTerrainPreservesRepaintedAndErasedTiles(t *testing.T) {
	tm := DefaultTilemap2D()
	tm.Tileset.ID.Lo = 9
	tm.TerrainPatterns = []TerrainPattern{{Value: 2, Tile: 1}}
	a, b, c, d := CellCoord{X: -33, Y: 1}, CellCoord{X: -32, Y: 1}, CellCoord{X: -31, Y: 1}, CellCoord{X: -30, Y: 1}
	grid := map[CellCoord]int32{a: 2, b: 2, c: 2, d: 2}
	bake := func() {
		t.Helper()
		encoded := EncodeIntGrid(grid)
		result, err := PrepareTerrainGrid(&tm, encoded)
		if err != nil {
			t.Fatal(err)
		}
		tm.IntGridData, tm.ChunkData, tm.TerrainBakeData = encoded, result.Chunks, result.Ownership
	}
	bake()
	layer := tm.LayerState()
	override := CellValue{Ref: TileRef{Tileset: tm.Tileset.ID, Tile: 8}}
	layer.SetCell(a, override)
	layer.SetCell(b, CellValue{})
	if err := tm.MarkModifiedChecked(); err != nil {
		t.Fatal(err)
	}
	delete(grid, d)
	tm.TerrainPatterns[0].Tile = 2
	bake()
	layer = tm.LayerState()
	if layer.GetCell(a) != override || !layer.GetCell(b).IsEmpty() || layer.GetCell(c).Ref.Tile != 2 || !layer.GetCell(d).IsEmpty() {
		t.Fatal("regeneration changed manual edits or kept outdated generated terrain")
	}
}
