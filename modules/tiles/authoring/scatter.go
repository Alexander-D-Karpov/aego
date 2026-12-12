package authoring

import (
	"context"
	"fmt"

	"aego/core/ids"
	"aego/core/noise"
	"aego/format/aetext"
	"aego/modules/tiles"
	"aego/scene"
	"aego/scene/mutate"
)

// ScatterOps places linked prefab instances at cell centers. Density uses a
// world-space field and an independent coordinate draw. A repeated stroke
// leaves existing instances, including hand-edited transforms, alone.
func ScatterOps(ctx context.Context, sc *scene.Scene, parent scene.NodeHandle, prefab ids.AssetID, area tiles.CellRect, seed int64, rate float32, spacing int32) ([]mutate.Op, error) {
	tm, ok := scene.Get[tiles.Tilemap2D](sc, parent)
	width, height := int64(area.MaxX)-int64(area.MinX)+1, int64(area.MaxY)-int64(area.MinY)+1
	if !ok || prefab.IsZero() || !(rate >= 0 && rate <= 1) || spacing < 1 || width < 1 || height < 1 || width > 4096/height {
		return nil, fmt.Errorf("scatter needs a tile layer, a prefab, and at most 4096 cells")
	}
	config := noise.Default()
	var depth noise.Axis
	if tm.NoiseRecipe != "" {
		recipe, err := tiles.DecodeElevationRecipe(tm.NoiseRecipe)
		if err != nil {
			return nil, err
		}
		config, depth = recipe.Config, recipe.Depth()
	}
	config.Seed, config.OutputRange = seed, noise.Unit
	sampler, err := noise.Prepare(config)
	if err != nil {
		return nil, err
	}
	grid := noise.Grid{X: int64(area.MinX), Y: int64(area.MinY), Width: int(width), Height: int(height), Center: true}
	if err := sampler.ValidateGrid(grid, depth); err != nil {
		return nil, err
	}
	layer := sc.ID(parent)
	owner := ids.DeriveNodeID(layer, ids.NodeID{Hi: prefab.Hi, Lo: prefab.Lo})
	parentRef := "#" + layer.String()
	spec := tm.GridSpec()
	locks, err := tm.LockedMapChecked()
	if err != nil {
		return nil, err
	}
	var ops []mutate.Op
	for row := range height {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for col := range width {
			cell := tiles.CellCoord{X: int32(grid.X + col), Y: int32(grid.Y + row)}
			if locks[cell] || tiles.FloorMod(cell.X, spacing) != 0 || tiles.FloorMod(cell.Y, spacing) != 0 {
				continue
			}
			x, y := noise.Axis{Cell: int64(cell.X), Local: .5}, noise.Axis{Cell: int64(cell.Y), Local: .5}
			var value float32
			if config.Dimensions == noise.D3 {
				value, err = sampler.SampleCell3(x, y, depth)
			} else {
				value, err = sampler.SampleCell2(x, y)
			}
			if err != nil {
				return nil, err
			}
			if tiles.CellRandFloat(uint64(seed), cell, 1, 1) >= value*rate {
				continue
			}
			id := ids.DeriveNodeID(owner, ids.NodeID{Hi: 0x7363617474657201, Lo: uint64(uint32(cell.X))<<32 | uint64(uint32(cell.Y))})
			if sc.IsAlive(sc.Handle(id)) {
				continue
			}
			if len(ops) >= 512 {
				return nil, fmt.Errorf("scatter exceeds 256 instances per stroke")
			}
			pos := spec.CellCenterLocal(cell)
			ops = append(ops, mutate.Instantiate(parentRef, prefab.String()).WithID(id.String()), mutate.SetValue("#"+id.String(), "transform.position", aetext.List(aetext.Float32(pos.X), aetext.Float32(pos.Y))))
		}
	}
	return ops, ctx.Err()
}
