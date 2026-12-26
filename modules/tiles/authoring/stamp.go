package authoring

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/scene/mutate"
)

func CaptureStamp(ctx context.Context, name string, tm *tiles.Tilemap2D, from, to tiles.CellCoord) (asset.Stamp, error) {
	x0, y0 := min(from.X, to.X), min(from.Y, to.Y)
	width, height := int64(max(from.X, to.X))-int64(x0)+1, int64(max(from.Y, to.Y))-int64(y0)+1
	if width > asset.MaxStampCells/height {
		return asset.Stamp{}, fmt.Errorf("stamp selection exceeds %d cells", asset.MaxStampCells)
	}
	layer, err := tm.LayerStateChecked()
	if err != nil {
		return asset.Stamp{}, err
	}
	out := asset.StampLayer{Name: name}
	for dy := range height {
		if err := ctx.Err(); err != nil {
			return asset.Stamp{}, err
		}
		for dx := range width {
			c := tiles.CellCoord{X: x0 + int32(dx), Y: y0 + int32(dy)}
			v := layer.GetCell(c)
			if v.IsEmpty() {
				continue
			}
			out.Cells = append(out.Cells, asset.StampCell{X: c.X - from.X, Y: c.Y - from.Y, Tileset: v.Ref.Tileset.String(), Tile: v.Ref.Tile, Alternative: v.Ref.Alternative, Transform: uint8(v.Transform)})
		}
	}
	s := asset.Stamp{Version: 1, Layers: []asset.StampLayer{out}}
	_, err = s.Dependencies()
	return s, err
}

// CaptureStampLayers stores each selected layer in the same cell coordinate space.
func CaptureStampLayers(ctx context.Context, layers map[string]StampTarget, from, to tiles.CellCoord) (asset.Stamp, error) {
	result := asset.Stamp{Version: 1}
	if len(layers) == 0 || len(layers) > 64 {
		return asset.Stamp{}, fmt.Errorf("select between 1 and 64 stamp layers")
	}
	used := map[*tiles.Tilemap2D]bool{}
	total := 0
	for _, name := range slices.Sorted(maps.Keys(layers)) {
		tm := layers[name].Map
		if tm == nil || used[tm] {
			return asset.Stamp{}, fmt.Errorf("select a distinct tilemap for layer %q", name)
		}
		used[tm] = true
		single, err := CaptureStamp(ctx, name, tm, from, to)
		if err != nil {
			return asset.Stamp{}, fmt.Errorf("%s: %w", name, err)
		}
		total += len(single.Layers[0].Cells)
		if total > asset.MaxStampCells {
			return asset.Stamp{}, fmt.Errorf("combined stamp exceeds %d cells", asset.MaxStampCells)
		}
		result.Layers = append(result.Layers, single.Layers[0])
	}
	return result, nil
}

// StampTarget ties each named source layer to an explicitly selected destination.
type StampTarget struct {
	Node string
	Map  *tiles.Tilemap2D
}

func StampOps(ctx context.Context, s asset.Stamp, targets map[string]StampTarget, pivot tiles.CellCoord, tr tiles.TileTransform) ([]mutate.Op, error) {
	if _, err := s.Dependencies(); err != nil {
		return nil, err
	}
	if tr > tiles.TransformMask {
		return nil, fmt.Errorf("unknown stamp transform %d", tr)
	}
	used := map[*tiles.Tilemap2D]bool{}
	var ops []mutate.Op
	for _, src := range s.Layers {
		target := targets[src.Name]
		if target.Map == nil || target.Node == "" || used[target.Map] {
			return nil, fmt.Errorf("select a distinct destination for stamp layer %q", src.Name)
		}
		used[target.Map] = true
		layer, err := target.Map.EditableLayerCopy()
		if err != nil {
			return nil, err
		}
		locks, err := target.Map.LockedMapChecked()
		if err != nil {
			return nil, err
		}
		changed := false
		var primary ids.AssetID
		for _, c := range src.Cells {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			pos, ok := StampPosition(pivot, c, tr)
			if !ok {
				return nil, fmt.Errorf("stamp position outside tile grid")
			}
			set, _ := ids.ParseAssetID(c.Tileset)
			value := tiles.CellValue{Ref: tiles.TileRef{Tileset: set, Tile: c.Tile, Alternative: c.Alternative}, Transform: tiles.TileTransform(c.Transform).Compose(tr)}
			if layer.GetCell(pos) == value {
				continue
			}
			if locks[pos] {
				return nil, fmt.Errorf("stamp conflicts with locked cell %v", pos)
			}
			layer.SetCell(pos, value)
			if primary.IsZero() {
				primary = set
			}
			changed = true
		}
		if !changed {
			continue
		}
		if target.Map.Tileset.ID.IsZero() {
			ops = append(ops, mutate.SetValue(target.Node, tiles.NameTilemap+".tileset", aetext.AssetRef(primary.String())))
		}
		ops = append(ops, mutate.TilemapChunkSet(target.Node, tiles.NameTilemap+".chunkData", tiles.EncodeLayerChunks(layer)))
	}
	return ops, ctx.Err()
}

func StampPosition(pivot tiles.CellCoord, c asset.StampCell, tr tiles.TileTransform) (tiles.CellCoord, bool) {
	dx, dy := int64(c.X), int64(c.Y)
	if tr&tiles.TransformFlipD != 0 {
		dx, dy = dy, dx
	}
	if tr&tiles.TransformFlipH != 0 {
		dx = -dx
	}
	if tr&tiles.TransformFlipV != 0 {
		dy = -dy
	}
	x, y := int64(pivot.X)+dx, int64(pivot.Y)+dy
	if x < math.MinInt32 || x > math.MaxInt32 || y < math.MinInt32 || y > math.MaxInt32 {
		return tiles.CellCoord{}, false
	}
	return tiles.CellCoord{X: int32(x), Y: int32(y)}, true
}
