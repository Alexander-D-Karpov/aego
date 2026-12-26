package tiles

import (
	"context"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
)

func TestPrepareCaveBakeLeavesLiveLayerUntouched(t *testing.T) {
	tm := DefaultTilemap2D()
	tm.Tileset.ID = ids.AssetID{Lo: 17}
	layer := tm.LayerState()
	cell := CellCoord{X: 0, Y: 0}
	manual := CellValue{Ref: TileRef{Tileset: tm.Tileset.ID, Tile: 4}}
	layer.SetCell(cell, manual)
	tm.LockedMap()[cell] = true
	if err := tm.MarkModifiedChecked(); err != nil {
		t.Fatal(err)
	}
	before := tm.ChunkData
	bake := func() string {
		got, err := PrepareCaveBake(context.Background(), &tm, -9007199254740993, 64, 47, 2)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := bake()
	if got == before || got != bake() || EncodeLayerChunks(layer) != before || tm.ChunkData != before {
		t.Fatal("bake altered source or was not reproducible")
	}
	prepared := NewTilemapLayer("prepared", tm.GridSpec())
	if err := DecodeLayerChunks(prepared, got); err != nil || prepared.GetCell(cell) != manual {
		t.Fatalf("locked cell lost: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PrepareCaveBake(ctx, &tm, 1, 32, 32, 2); err == nil {
		t.Fatal("cancelled bake succeeded")
	}
	tm.LockedData = "broken"
	if _, err := PrepareCaveBake(context.Background(), &tm, 1, 32, 32, 2); err == nil {
		t.Fatal("invalid lock data accepted")
	}
}

func TestRoomGeneratorCrossesNegativeChunkSeam(t *testing.T) {
	r := GeneratorRecipe{Algorithm: GenRooms, Version: 1, WorldSeed: 7, Bounds: CellRect{MinX: -32, MinY: -16, MaxX: 31, MaxY: 31}, WallValue: 1}
	for _, x := range []int32{0, -1} {
		part, err := GenerateChunkIntGrid(context.Background(), r, ChunkCoord{X: x}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for cx := max(r.Bounds.MinX+1, x*32); cx <= min(r.Bounds.MaxX-1, x*32+31); cx++ {
			if value, ok := part[CellCoord{X: cx, Y: 8}]; !ok || value != 0 {
				t.Fatalf("corridor blocked at %d", cx)
			}
		}
	}
}

func TestCaveRegenerationOwnsOnlyGeneratedTiles(t *testing.T) {
	tm := DefaultTilemap2D()
	tm.Tileset.ID = ids.AssetID{Lo: 1}
	foreign, erased, edge := CellCoord{X: 0, Y: 0}, CellCoord{X: 1, Y: 0}, CellCoord{X: 31, Y: 0}
	manual := CellValue{Ref: TileRef{Tileset: tm.Tileset.ID, Tile: 77}}
	tm.LayerState().SetCell(foreign, manual)
	if err := tm.MarkModifiedChecked(); err != nil {
		t.Fatal(err)
	}
	bake := func(size int, tile asset.TileID) {
		t.Helper()
		result, err := PrepareOwnedCaveBake(context.Background(), &tm, 19, size, size, tile)
		if err != nil {
			t.Fatal(err)
		}
		tm.ChunkData, tm.CaveBakeData = result.Chunks, result.Ownership
	}
	bake(32, 1)
	l := tm.LayerState()
	if l.GetCell(foreign) != manual || l.GetCell(edge).Ref.Tile != 1 {
		t.Fatal("incorrect initial ownership")
	}
	l.SetCell(erased, CellValue{})
	if err := tm.MarkModifiedChecked(); err != nil {
		t.Fatal(err)
	}
	bake(16, 2)
	if !tm.LayerState().GetCell(edge).IsEmpty() {
		t.Fatal("old generated boundary remained")
	}
	bake(32, 3)
	l = tm.LayerState()
	if l.GetCell(foreign) != manual || !l.GetCell(erased).IsEmpty() || l.GetCell(edge).Ref.Tile != 3 {
		t.Fatal("lost override or failed to replace generated boundary")
	}
}
