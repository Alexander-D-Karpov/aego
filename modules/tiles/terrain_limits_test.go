package tiles

import (
	"math"
	"testing"

	"go.akarpov.ru/aego/core/ids"
)

func TestTerrainAtCoordinateLimits(t *testing.T) {
	grid := map[CellCoord]int32{{X: math.MinInt32}: 7, {X: math.MaxInt32}: 7}
	layer := NewTilemapLayer("ground", DefaultGridSpec())
	ref := TileRef{Tileset: ids.NewAssetID(), Tile: 11}
	for c := range grid {
		region := CellRect{MinX: c.X, MinY: c.Y, MaxX: c.X, MaxY: c.Y}
		if got := layer.FillRect(region, CellValue{Ref: ref}); got != 1 {
			t.Fatalf("painted %d cells at %v", got, c)
		}
		edits, missing := EvaluateTerrainRegion(grid, nil, &TerrainRuleSet{}, layer, region)
		if len(edits) != 0 || len(missing) != 1 || missing[0].Code != CodeMissingTerrain || missing[0].Cell != c || missing[0].Mask != 0 {
			t.Fatalf("terrain at %v: edits=%v problems=%v", c, edits, missing)
		}
		if got := layer.ClearRect(region); got != 1 {
			t.Fatalf("cleared %d cells at %v", got, c)
		}
	}
}
