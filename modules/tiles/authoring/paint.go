package authoring

import (
	"context"
	"fmt"

	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/scene/mutate"
)

type PaintTool int

const (
	PaintLine PaintTool = iota
	PaintRectangle
	PaintFill
	PaintFreehand
)

// Prepare all cell changes on a snapshot so a rejected or cancelled brush leaves the scene intact.
func PaintOps(ctx context.Context, node string, tm *tiles.Tilemap2D, tool PaintTool, start, end tiles.CellCoord, value tiles.CellValue) ([]mutate.Op, error) {
	return strokeOps(ctx, node, tm, tool, []tiles.CellCoord{start, end}, value)
}

func FreehandOps(ctx context.Context, node string, tm *tiles.Tilemap2D, points []tiles.CellCoord, value tiles.CellValue) ([]mutate.Op, error) {
	return strokeOps(ctx, node, tm, PaintFreehand, points, value)
}

func strokeOps(ctx context.Context, node string, tm *tiles.Tilemap2D, tool PaintTool, points []tiles.CellCoord, value tiles.CellValue) ([]mutate.Op, error) {
	if len(points) == 0 {
		return nil, nil
	}
	if len(points) > 4096 {
		return nil, fmt.Errorf("too many points in the tile stroke")
	}
	start, end := points[0], points[len(points)-1]
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	const limit = 65536
	width := int64(max(start.X, end.X)) - int64(min(start.X, end.X)) + 1
	height := int64(max(start.Y, end.Y)) - int64(min(start.Y, end.Y)) + 1
	if tool == PaintLine && max(width, height) > limit || tool == PaintRectangle && (width > limit || height > limit/width) {
		return nil, fmt.Errorf("tile brush exceeds %d cells", limit)
	}
	layer, err := tm.EditableLayerCopy()
	if err != nil {
		return nil, err
	}
	changed := false
	write := func(cell tiles.CellCoord) {
		if layer.GetCell(cell) != value {
			layer.SetCell(cell, value)
			changed = true
		}
	}
	switch tool {
	case PaintFill:
		edits, err := tiles.FloodFill(ctx, layer, start, value, nil, limit)
		if err != nil {
			return nil, err
		}
		for _, edit := range edits {
			write(edit.Cell)
		}
	case PaintLine, PaintFreehand:
		var line []tiles.CellCoord
		prev := start
		budget := int64(limit)
		for _, point := range points {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			dx := int64(max(prev.X, point.X)) - int64(min(prev.X, point.X))
			dy := int64(max(prev.Y, point.Y)) - int64(min(prev.Y, point.Y))
			budget -= max(dx, dy)
			if budget < 1 {
				return nil, fmt.Errorf("tile brush exceeds %d cells", limit)
			}
			line = tiles.BresenhamLine(prev, point, line[:0])
			for _, c := range line {
				write(c)
			}
			prev = point
		}
	case PaintRectangle:
		x0, y0 := min(start.X, end.X), min(start.Y, end.Y)
		for y := range height {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			for x := range width {
				write(tiles.CellCoord{X: int32(int64(x0) + x), Y: int32(int64(y0) + y)})
			}
		}
	default:
		return nil, fmt.Errorf("invalid tile brush")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !changed {
		return nil, nil
	}
	var ops []mutate.Op
	if tm.Tileset.ID.IsZero() && !value.IsEmpty() {
		ops = append(ops, mutate.SetValue(node, tiles.NameTilemap+".tileset", aetext.AssetRef(value.Ref.Tileset.String())))
	}
	return append(ops, mutate.TilemapChunkSet(node, tiles.NameTilemap+".chunkData", tiles.EncodeLayerChunks(layer))), nil
}
