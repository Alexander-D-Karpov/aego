package tiles

import (
	"encoding/base64"
	"encoding/binary"
	"slices"
	"strconv"
	"testing"

	"go.akarpov.ru/aego/core/ids"
)

func TestDecodeLayerChunksRejectsCorruptionWithoutChangingLayer(t *testing.T) {
	source := NewTilemapLayer("source", DefaultGridSpec())
	source.SetCell(CellCoord{}, CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 1}})
	raw, err := base64.StdEncoding.DecodeString(EncodeLayerChunks(source))
	if err != nil {
		t.Fatal(err)
	}
	// Header (4), version and coordinate (10), palette count (2), entry (22), cell count (2), cell (5).
	if len(raw) != 45 {
		t.Fatalf("unexpected one-cell encoding length: %d", len(raw))
	}
	type malformed struct {
		name string
		data string
	}
	cases := []malformed{{"invalid base64", "!"}}
	for i := 1; i < len(raw); i++ {
		cases = append(cases, malformed{"truncated " + strconv.Itoa(i), base64.StdEncoding.EncodeToString(raw[:i])})
	}
	modify := func(name string, f func([]byte) []byte) {
		cases = append(cases, malformed{name, base64.StdEncoding.EncodeToString(f(slices.Clone(raw)))})
	}
	modify("unknown version", func(b []byte) []byte { binary.LittleEndian.PutUint16(b[4:6], 2); return b })
	modify("out of range chunk", func(b []byte) []byte { binary.LittleEndian.PutUint32(b[6:10], ^uint32(0)>>1); return b })
	modify("oversized count", func(b []byte) []byte { binary.LittleEndian.PutUint32(b[:4], ^uint32(0)); return b })
	modify("trailing byte", func(b []byte) []byte { return append(b, 1) })
	modify("truncated palette", func(b []byte) []byte { binary.LittleEndian.PutUint16(b[14:16], ^uint16(0)); return b })
	modify("out of range cell", func(b []byte) []byte { binary.LittleEndian.PutUint16(b[40:42], CellsPerChunk); return b })
	modify("invalid palette index", func(b []byte) []byte { binary.LittleEndian.PutUint16(b[42:44], 0); return b })
	modify("invalid transform", func(b []byte) []byte { b[44] = byte(TransformMask) + 1; return b })
	modify("duplicate cell", func(b []byte) []byte {
		binary.LittleEndian.PutUint16(b[38:40], 2)
		return append(b, b[40:45]...)
	})
	modify("duplicate chunk", func(b []byte) []byte {
		binary.LittleEndian.PutUint32(b[:4], 2)
		return append(b, b[4:]...)
	})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			layer := NewTilemapLayer("existing", DefaultGridSpec())
			at := CellCoord{X: -4, Y: 33}
			want := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 2}, Tile: 2}}
			layer.SetCell(at, want)
			before, revision := EncodeLayerChunks(layer), layer.Revision
			if err := DecodeLayerChunks(layer, tc.data); err == nil {
				t.Fatal("malformed layer was accepted")
			}
			if got := layer.GetCell(at); got != want || layer.Revision != revision || EncodeLayerChunks(layer) != before {
				t.Fatal("failed decode changed the existing layer")
			}
		})
	}
}

func TestDecodeLayerChunksRoundTripMultipleChunks(t *testing.T) {
	source := NewTilemapLayer("source", DefaultGridSpec())
	first, second := CellCoord{X: -33, Y: 32}, CellCoord{X: 34, Y: -1}
	a := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 1}, Tile: 1}, Transform: TransformFlipH}
	b := CellValue{Ref: TileRef{Tileset: ids.AssetID{Lo: 2}, Tile: 9, Alternative: 2}, Transform: TransformFlipV}
	source.SetCell(first, a)
	source.SetCell(second, b)
	encoded := EncodeLayerChunks(source)
	dest := NewTilemapLayer("dest", DefaultGridSpec())
	if err := DecodeLayerChunks(dest, encoded); err != nil {
		t.Fatal(err)
	}
	if dest.GetCell(first) != a || dest.GetCell(second) != b || EncodeLayerChunks(dest) != encoded {
		t.Fatal("valid multi-chunk data did not round trip")
	}
}
