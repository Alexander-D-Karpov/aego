package tiles

import (
	"context"
	"fmt"

	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/scene/sceneio"
)

// Generate only explicitly requested fields. Source overrides are merged on the worker. Saved instance edits are restored later at the activation boundary.
func prepareLevelScene(ctx context.Context, raw []byte) (*sceneio.PreparedScene, error) {
	const maxRegionCells = 1 << 20
	remaining := maxRegionCells
	var prepare func(*aetext.Node) error
	prepare = func(n *aetext.Node) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if n.Head == "component" && n.Label == NameTilemap {
			field := func(key string) string {
				v, _ := n.Field(key)
				return v.Str
			}
			if encoded := field("noiseRecipe"); encoded != "" {
				recipe, err := DecodeElevationRecipe(encoded)
				if err != nil {
					return err
				}
				if recipe.Version == RegionElevationVersion {
					remaining -= recipe.Grid.Width * recipe.Grid.Height
					if remaining < 0 {
						return fmt.Errorf("region elevation exceeds %d generated cells", maxRegionCells)
					}
					mask, err := recipe.Generate(ctx)
					if err != nil {
						return err
					}
					layer := Tilemap2D{IntGridData: field("intGridData"), LockedData: field("lockedData"), NoiseBakeData: field("noiseBakeData")}
					grid, owned, err := PrepareNoiseMask(&layer, mask)
					if err != nil {
						return err
					}
					n.SetField("intGridData", aetext.String(grid))
					n.SetField("noiseBakeData", aetext.String(owned))
				}
			}
			return nil
		}
		for _, child := range n.Blocks {
			if err := prepare(child); err != nil {
				return err
			}
		}
		return nil
	}
	return sceneio.PrepareSceneWith(raw, "level.aescene", prepare)
}
