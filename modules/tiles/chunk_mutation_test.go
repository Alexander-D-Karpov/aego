package tiles

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/mutate"
	"go.akarpov.ru/aego/scene/sceneio"
)

func TestTilemapChunkSetRefreshesCachedLayerAndUndo(t *testing.T) {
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
	coord := CellCoord{X: -1, Y: 32}
	old := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 1}}
	changed := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 2}}
	tm.LayerState().SetCell(coord, old)
	tm.MarkModified()
	s.Flush()
	tm, ok := scene.Get[Tilemap2D](s, node)
	if !ok {
		t.Fatal("tilemap disappeared after flush")
	}
	retained := tm.LayerState()
	retained.ConsumeDirtyChunks(nil)
	revision, notifications := retained.Revision, 0
	retained.Observe(func(CellRect) {
		notifications++
		if _, err := tm.LayerStateChecked(); err != nil {
			t.Errorf("observer could not read the replaced layer: %v", err)
		}
	})
	working := NewTilemapLayer("working", tm.GridSpec())
	if err := DecodeLayerChunks(working, tm.ChunkData); err != nil {
		t.Fatal(err)
	}
	working.SetCell(coord, changed)
	doc := mutate.Wrap(s, "map.aescene", false, mutate.Env{Types: types})
	tx := mutate.Tx{Ops: []mutate.Op{mutate.TilemapChunkSet("#"+s.ID(node).String(), NameTilemap+".chunkData", EncodeLayerChunks(working))}}
	if _, err := doc.DryRun(tx); err != nil {
		t.Fatal(err)
	}
	if got := tm.LayerState().GetCell(coord); got != old || notifications != 0 {
		t.Fatalf("dry run changed the live layer: %+v, notifications=%d", got, notifications)
	}
	result, err := doc.Apply(tx)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want CellValue, wantNotifications int) {
		t.Helper()
		current, ok := scene.Get[Tilemap2D](s, node)
		if !ok {
			t.Fatal("tilemap disappeared")
		}
		layer, layerErr := current.LayerStateChecked()
		if got := layer.GetCell(coord); layerErr != nil || got != want {
			t.Fatalf("cached tile = %+v, want %+v; error=%v", got, want, layerErr)
		}
		if layer != retained || layer.Revision <= revision || notifications != wantNotifications || len(layer.ConsumeDirtyChunks(nil)) == 0 {
			t.Fatalf("layer identity, revision, invalidation or observers lost: retained=%v revision=%d notifications=%d", layer == retained, layer.Revision, notifications)
		}
		loaded, report, err := sceneio.Load(doc.Bytes(), "map.aescene", types, nil, sceneio.LoadOptions{KeepIDs: true})
		if err != nil || len(report.Warnings) != 0 {
			t.Fatalf("cannot reload changed scene: %v, %+v", err, report)
		}
		loadedMap, ok := scene.Get[Tilemap2D](loaded, loaded.Handle(s.ID(node)))
		if !ok || loadedMap.LayerState().GetCell(coord) != want {
			t.Fatal("saved and in-memory tilemaps differ")
		}
		revision = layer.Revision
	}
	check(changed, 1)
	if _, err := doc.Apply(result.Inverse); err != nil {
		t.Fatal(err)
	}
	check(old, 2)
	if _, err := doc.Apply(result.Redo); err != nil {
		t.Fatal(err)
	}
	check(changed, 3)
}

func TestTilemapDoesNotOverwriteInvalidEncodedChunks(t *testing.T) {
	tm := DefaultTilemap2D()
	tm.ChunkData = "AQ=="
	if _, err := tm.LayerStateChecked(); err == nil {
		t.Fatal("truncated chunks were accepted")
	}
	tm.LayerState().SetCell(CellCoord{}, CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 1}})
	if err := tm.MarkModifiedChecked(); err == nil {
		t.Fatal("an edit was committed over invalid encoded chunks")
	}
	tm.MarkModified()
	tm.SyncEncoded()
	if tm.ChunkData != "AQ==" {
		t.Fatal("invalid source was overwritten")
	}
}

func TestTilemapKeepsUncommittedLayerWhenEncodedChunksChange(t *testing.T) {
	tm := DefaultTilemap2D()
	original := tm.ChunkData
	layer := tm.LayerState()
	cell := CellCoord{X: 1}
	local := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 1}}
	layer.SetCell(cell, local)
	external := NewTilemapLayer("external", tm.GridSpec())
	external.SetCell(CellCoord{X: 2}, CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 2}, Tile: 2}})
	replacement := EncodeLayerChunks(external)
	tm.ChunkData = replacement
	if _, err := tm.LayerStateChecked(); err == nil {
		t.Fatal("a source change replaced uncommitted layer edits")
	}
	if err := tm.MarkModifiedChecked(); err == nil {
		t.Fatal("uncommitted layer edits overwrote a source change")
	}
	if tm.ChunkData != replacement || layer.GetCell(cell) != local {
		t.Fatal("the source change or the uncommitted layer was lost")
	}
	tm.ChunkData = original
	if err := tm.MarkModifiedChecked(); err != nil {
		t.Fatalf("cannot commit after restoring the source: %v", err)
	}
	if tm.LayerState().GetCell(cell) != local || tm.ChunkData == original {
		t.Fatal("the retained layer edit was not committed")
	}
}

func TestTilemapDetectsRewoundRevisionWithDifferentLayer(t *testing.T) {
	tm := DefaultTilemap2D()
	layer := tm.LayerState()
	empty := layer.Capture(nil)
	cell := CellCoord{X: 1}
	first := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 1}}
	other := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 2}}
	layer.SetCell(cell, first)
	if err := tm.MarkModifiedChecked(); err != nil {
		t.Fatal(err)
	}
	committedRevision := layer.Revision
	layer.Restore(empty)
	layer.SetCell(cell, other)
	if layer.Revision != committedRevision {
		t.Fatal("fixture did not reproduce a repeated revision")
	}
	external := NewTilemapLayer("external", tm.GridSpec())
	external.SetCell(CellCoord{X: 2}, first)
	replacement := EncodeLayerChunks(external)
	tm.ChunkData = replacement
	if _, err := tm.LayerStateChecked(); err == nil {
		t.Fatal("matching revision hid uncommitted edits after rewind")
	}
	if tm.ChunkData != replacement || layer.GetCell(cell) != other {
		t.Fatal("source or rewound layer edits were lost")
	}
}

func TestTilemapKeepsCachedLayerOnInvalidReplacement(t *testing.T) {
	tm := DefaultTilemap2D()
	cell := CellCoord{X: 1, Y: 1}
	want := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 1}}
	layer := tm.LayerState()
	layer.SetCell(cell, want)
	if err := tm.MarkModifiedChecked(); err != nil {
		t.Fatal(err)
	}
	original := tm.ChunkData
	tm.ChunkData = "AQ=="
	got, err := tm.LayerStateChecked()
	if err == nil || got != layer || got.GetCell(cell) != want || tm.ChunkData != "AQ==" {
		t.Fatal("invalid replacement discarded the cached layer or source")
	}
	if err := tm.MarkModifiedChecked(); err == nil || tm.ChunkData != "AQ==" {
		t.Fatal("invalid replacement was silently overwritten")
	}
	tm.ChunkData = original
	if got, err := tm.LayerStateChecked(); err != nil || got != layer || got.GetCell(cell) != want {
		t.Fatalf("restoring the source did not recover the cached layer: %v", err)
	}
}
