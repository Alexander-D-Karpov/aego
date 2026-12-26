package authoring

import (
	"encoding/json"
	"math"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/tiles"
)

func TestStampRoundTripAndAtomicLayerMapping(t *testing.T) {
	set := ids.NewAssetID()
	tm := tiles.DefaultTilemap2D()
	tm.Tileset.ID = set
	layer := tm.LayerState()
	value := tiles.CellValue{Ref: tiles.TileRef{Tileset: set, Tile: 100000, Alternative: 3}, Transform: tiles.TransformFlipV}
	layer.SetCell(tiles.CellCoord{X: -32, Y: 1}, value)
	layer.SetCell(tiles.CellCoord{X: -33, Y: 0}, value)
	overlay := tiles.DefaultTilemap2D()
	overlay.Tileset.ID = set
	overlayValue := value
	overlayValue.Ref.Tile++
	overlay.LayerState().SetCell(tiles.CellCoord{X: -32, Y: 1}, overlayValue)
	sources := map[string]StampTarget{"Ground": {Map: &tm}, "Detail": {Map: &overlay}}
	s, err := CaptureStampLayers(t.Context(), sources, tiles.CellCoord{X: -32, Y: 1}, tiles.CellCoord{X: -33, Y: 0})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	s, err = asset.DecodeStamp(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Layers) != 2 || s.Layers[0].Name != "Detail" || len(s.Layers[0].Cells) != 1 || s.Layers[1].Name != "Ground" || len(s.Layers[1].Cells) != 2 {
		t.Fatalf("unexpected captured layers: %+v", s.Layers)
	}
	ground, detail := tiles.DefaultTilemap2D(), tiles.DefaultTilemap2D()
	targets := map[string]StampTarget{"Ground": {Node: "Ground", Map: &ground}, "Detail": {Node: "Detail", Map: &detail}}
	for tr := tiles.TransformNone; tr <= tiles.TransformMask; tr++ {
		pivot := tiles.CellCoord{X: 31, Y: -32}
		ops, err := StampOps(t.Context(), s, targets, pivot, tr)
		if err != nil || len(ops) != 4 {
			t.Fatalf("transform %v: %v, %v", tr, ops, err)
		}
		got := tiles.DefaultTilemap2D()
		got.Tileset.ID = set
		got.ChunkData = ops[3].Value.Str
		out, err := got.LayerStateChecked()
		if err != nil {
			t.Fatal(err)
		}
		want := value
		want.Transform = value.Transform.Compose(tr)
		if out.GetCell(pivot) != want {
			t.Fatalf("lost pivot, TileID, alternative or transform: %v", out.GetCell(pivot))
		}
		point, ok := StampPosition(pivot, s.Layers[1].Cells[0], tr)
		if !ok || out.GetCell(point) != want {
			t.Fatal("lost offset")
		}
	}
	for _, bad := range []map[string]StampTarget{{"Ground": targets["Ground"]}, {"Ground": targets["Ground"], "Detail": targets["Ground"]}} {
		if ops, err := StampOps(t.Context(), s, bad, tiles.CellCoord{}, 0); err == nil || len(ops) != 0 {
			t.Fatal("accepted ambiguous layer mapping")
		}
	}
	if ops, err := StampOps(t.Context(), s, targets, tiles.CellCoord{X: math.MinInt32}, 0); err == nil || len(ops) != 0 {
		t.Fatal("accepted coordinate overflow")
	}
	if ground.ChunkData != "" || detail.ChunkData != "" {
		t.Fatal("planning changed destination")
	}
}
