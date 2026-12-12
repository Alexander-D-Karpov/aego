package tiles

import (
	"testing"

	"aego/asset"
	"aego/core/ids"
)

func TestChunkCompactsPaletteBeforeIndexOverflow(t *testing.T) {
	ch := NewChunk(ChunkCoord{})
	ch.palette = make([]TileRef, int(^uint16(0)))
	for i := range ch.palette {
		ch.palette[i] = TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: asset.TileID(i + 1)}
	}
	ch.cells[0], ch.cells[1], ch.nonEmpty = 1, ^uint16(0), 2
	retained := ch.At(1, 0)
	replacement := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: asset.TileID(len(ch.palette) + 1)}}
	if !ch.Set(0, 0, replacement) {
		t.Fatal("new tile was not recorded")
	}
	if got := ch.At(0, 0); got != replacement {
		t.Fatalf("palette overflow lost the new tile: got %+v, want %+v", got, replacement)
	}
	if ch.At(1, 0) != retained || ch.NonEmptyCount() != 2 {
		t.Fatal("palette compaction changed an unrelated tile or the cell count")
	}
	if len(ch.palette) > CellsPerChunk+1 {
		t.Fatalf("unused palette entries were not compacted: %d", len(ch.palette))
	}
	layer := NewTilemapLayer("palette", DefaultGridSpec())
	layer.chunks[ch.Coord] = ch
	decoded := NewTilemapLayer("decoded", DefaultGridSpec())
	if err := DecodeLayerChunks(decoded, EncodeLayerChunks(layer)); err != nil {
		t.Fatal(err)
	}
	if decoded.GetCell(CellCoord{}) != replacement || decoded.GetCell(CellCoord{X: 1}) != retained {
		t.Fatal("compacted palette did not survive serialization")
	}
}

func TestChunkEncodingDependsOnlyOnFinalCells(t *testing.T) {
	a := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 19}, Transform: TransformFlipV}
	b := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 2}, Tile: 3, Alternative: 2}}
	first, second := CellCoord{X: -4, Y: 9}, CellCoord{X: -2, Y: 10}
	painted := NewTilemapLayer("painted", DefaultGridSpec())
	painted.SetCell(second, a)
	painted.SetCell(first, b)
	painted.SetCell(second, b)
	painted.SetCell(first, a)
	erased := CellCoord{X: -3, Y: 10}
	painted.SetCell(erased, CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 888}})
	painted.SetCell(erased, CellValue{})
	baked := NewTilemapLayer("baked", DefaultGridSpec())
	baked.SetCell(second, b)
	baked.SetCell(first, a)
	if EncodeLayerChunks(painted) != EncodeLayerChunks(baked) {
		t.Fatal("painting and baking identical cells produced different serialized chunks")
	}
}

func TestChunkSetUsesLocalCoordinatesAndCanonicalValues(t *testing.T) {
	ch := NewChunk(ChunkCoord{})
	v := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 4}}
	ch.Set(0, 1, v)
	for _, pos := range [][2]int{{ChunkSize, 0}, {-1, 1}, {0, ChunkSize}, {0, -1}} {
		if ch.Set(pos[0], pos[1], v) || ch.NonEmptyCount() != 1 || ch.At(0, 1) != v {
			t.Fatalf("out-of-chunk write at %v changed the chunk", pos)
		}
	}
	rev := ch.Revision
	if ch.Set(0, 1, CellValue{Ref: v.Ref, Transform: ^TransformMask}) ||
		ch.Set(0, 0, CellValue{Transform: TransformFlipH}) || ch.Revision != rev {
		t.Fatal("an equivalent cell value was reported as a change")
	}
}

// The fixture covers a 1000 x 1000 orthogonal grid. Each group of 20
// consecutive cells contains three occupied cells and four tile variants
// alternate across the map. Decode includes base64 and layer publication.
func BenchmarkLayerChunkStorage(b *testing.B) {
	layer := NewTilemapLayer("terrain", DefaultGridSpec())
	set := ids.AssetID{Lo: 1}
	for y := range 1000 {
		for x := range 1000 {
			if (x+7*y)%20 >= 3 {
				continue
			}
			layer.SetCell(CellCoord{X: int32(x - 500), Y: int32(y - 500)}, CellValue{
				Ref: TileRef{Tileset: set, Tile: asset.TileID(1 + (x+y)%4)},
			})
		}
	}
	encoded := EncodeLayerChunks(layer)
	b.Run("Encode", func(b *testing.B) {
		b.SetBytes(int64(len(encoded)))
		b.ReportAllocs()
		for b.Loop() {
			EncodeLayerChunks(layer)
		}
	})
	b.Run("Decode", func(b *testing.B) {
		b.SetBytes(int64(len(encoded)))
		b.ReportAllocs()
		for b.Loop() {
			decoded := NewTilemapLayer("terrain", DefaultGridSpec())
			if err := DecodeLayerChunks(decoded, encoded); err != nil {
				b.Fatal(err)
			}
		}
	})
}
