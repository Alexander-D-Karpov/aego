package authoring

import (
	"context"
	"math"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/tiles"
)

func TestTileBrushPlansBoundedEditsWithoutChangingTheScene(t *testing.T) {
	tm := tiles.DefaultTilemap2D()
	ref := tiles.TileRef{Tileset: ids.NewAssetID(), Tile: 7, Alternative: 2}
	value := tiles.CellValue{Ref: ref}
	start, end := tiles.CellCoord{X: -33, Y: -1}, tiles.CellCoord{X: 0, Y: 1}
	ops, err := PaintOps(t.Context(), "Ground", &tm, PaintRectangle, start, end, value)
	if err != nil || len(ops) != 2 || !tm.LayerState().GetCell(start).IsEmpty() {
		t.Fatalf("rectangle planning: %v, %+v", err, ops)
	}
	tm.Tileset.ID = ref.Tileset
	tm.ChunkData = ops[1].Value.Str
	layer, err := tm.LayerStateChecked()
	if err != nil {
		t.Fatal(err)
	}
	for y := start.Y; y <= end.Y; y++ {
		for x := start.X; x <= end.X; x++ {
			if got := layer.GetCell(tiles.CellCoord{X: x, Y: y}); got != value {
				t.Fatalf("missing rectangle cell %d,%d", x, y)
			}
		}
	}
	if ops, err := PaintOps(t.Context(), "Ground", &tm, PaintLine, end, start, value); err != nil || len(ops) != 0 {
		t.Fatal("repainting created a change")
	}
	clear, err := PaintOps(t.Context(), "Ground", &tm, PaintFill, start, end, tiles.CellValue{})
	if err != nil || len(clear) != 1 || layer.GetCell(start) != value {
		t.Fatal("fill changed its source", err)
	}
	tm.ChunkData = clear[0].Value.Str
	if !tm.LayerState().GetCell(end).IsEmpty() {
		t.Fatal("fill did not cross the seam")
	}
	for _, tool := range []PaintTool{PaintLine, PaintRectangle} {
		if _, err := PaintOps(t.Context(), "Ground", &tm, tool, tiles.CellCoord{X: math.MinInt32}, tiles.CellCoord{X: math.MaxInt32}, value); err == nil {
			t.Fatal("unbounded brush accepted")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := PaintOps(ctx, "Ground", &tm, PaintLine, start, end, value); err == nil {
		t.Fatal("cancelled edit published")
	}
}

func TestFreehandBrushInterpolatesCornersAndRepeatedVisits(t *testing.T) {
	tm := tiles.DefaultTilemap2D()
	tm.Tileset.ID = ids.NewAssetID()
	value := tiles.CellValue{Ref: tiles.TileRef{Tileset: tm.Tileset.ID, Tile: 3}}
	points := []tiles.CellCoord{{X: -34, Y: 3}, {X: -28, Y: 3}, {X: -28, Y: -2}, {X: -28, Y: 3}}
	ops, err := FreehandOps(t.Context(), "Ground", &tm, points, value)
	if err != nil || len(ops) != 1 {
		t.Fatalf("stroke: %v, %d ops", err, len(ops))
	}
	tm.ChunkData = ops[0].Value.Str
	layer := tm.LayerState()
	for x := int32(-34); x <= -28; x++ {
		if layer.GetCell(tiles.CellCoord{X: x, Y: 3}) != value {
			t.Fatal("horizontal hole", x)
		}
	}
	for y := int32(-2); y <= 3; y++ {
		if layer.GetCell(tiles.CellCoord{X: -28, Y: y}) != value {
			t.Fatal("vertical hole", y)
		}
	}
	if !layer.GetCell(tiles.CellCoord{X: -31, Y: 1}).IsEmpty() {
		t.Fatal("stroke cut the corner")
	}
}

// Measure the editor brush and layer rebuild across both chunk axes.
func BenchmarkPaintRectangle9x9(b *testing.B) {
	tm := tiles.DefaultTilemap2D()
	tm.Tileset.ID = ids.AssetID{Lo: 1}
	value := tiles.CellValue{Ref: tiles.TileRef{Tileset: tm.Tileset.ID, Tile: 1}}
	start := tiles.CellCoord{X: -4, Y: -4}
	end := tiles.CellCoord{X: 4, Y: 4}
	paint := func() {
		ops, err := PaintOps(b.Context(), "Ground", &tm, PaintRectangle, start, end, value)
		if err != nil || len(ops) != 1 {
			b.Fatalf("expected a single layer update, got %d: %v", len(ops), err)
		}
		tm.ChunkData = ops[0].Value.Str
		layer, err := tm.LayerStateChecked()
		if err != nil || layer.GetCell(start) != value || layer.GetCell(end) != value {
			b.Fatal("brush did not update both corners", err)
		}
		value.Transform ^= tiles.TransformFlipH
	}
	paint()
	b.ReportAllocs()
	for b.Loop() {
		paint()
	}
}
