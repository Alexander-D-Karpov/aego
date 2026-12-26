package tiles

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
)

func TestRepaintPreviewAndCancelRestoreOriginalCell(t *testing.T) {
	layer := NewTilemapLayer("Ground", DefaultGridSpec())
	cell := CellCoord{X: -1, Y: 32}
	original := CellValue{Ref: TileRef{Tileset: ids.NewAssetID(), Tile: 1}}
	changed := CellValue{Ref: TileRef{Tileset: original.Ref.Tileset, Tile: 2}, Transform: TransformFlipH}
	layer.SetCell(cell, original)
	stroke := NewStrokeAccumulator(layer)
	stroke.PaintCell(cell, changed)
	stroke.PaintCell(cell, original)
	if got := layer.GetCell(cell); got != original {
		t.Fatalf("live preview after repaint = %+v, want %+v", got, original)
	}
	if edits := stroke.Commit(); len(edits) != 0 {
		t.Fatalf("repainting the original should be a no-op: %+v", edits)
	}
	stroke.PaintCell(cell, changed)
	stroke.Cancel()
	if got := layer.GetCell(cell); got != original {
		t.Fatalf("cancel after repaint = %+v, want %+v", got, original)
	}
}
