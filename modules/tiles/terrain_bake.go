package tiles

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"maps"
	"math"
	"slices"

	"aego/asset"
)

// TerrainPattern addresses tiles in the primary TileSet. List order sets priority.
type TerrainPattern struct {
	Value     int32 `aego:"value"`
	Required  int32 `aego:"required,min=0,max=255"`
	Forbidden int32 `aego:"forbidden,min=0,max=255"`
	Tile      int64 `aego:"tile"`
}

func (d TerrainMissingDiag) Error() string {
	return fmt.Sprintf("%s: cell (%d,%d), IntGrid %d, neighbor mask 0x%02x has no matching tile", d.Code, d.Cell.X, d.Cell.Y, d.IntGridValue, d.Mask)
}

func (tm *Tilemap2D) terrainEdits(collect bool) ([]CellEdit, error) {
	grid, err := tm.IntGridMapChecked()
	if err != nil {
		return nil, err
	}
	locks, err := tm.LockedMapChecked()
	if err != nil {
		return nil, err
	}
	layer, err := tm.LayerStateChecked()
	if err != nil {
		return nil, err
	}
	if len(tm.TerrainPatterns) > 256 || len(grid) > 65536 || len(grid)*len(tm.TerrainPatterns) > 1<<20 {
		return nil, fmt.Errorf("terrain bake exceeds its budget of 65536 cells, 256 patterns or 1048576 pattern checks")
	}
	rules := TerrainRuleSet{Version: 1}
	for i, p := range tm.TerrainPatterns {
		if p.Value == 0 || p.Required < 0 || p.Required > 255 || p.Forbidden < 0 || p.Forbidden > 255 || p.Required&p.Forbidden != 0 || p.Tile < 1 || p.Tile > math.MaxUint32 {
			return nil, fmt.Errorf("invalid terrain pattern %d: check value, masks and TileID", i+1)
		}
		output := TileRef{Tileset: tm.Tileset.ID, Tile: asset.TileID(p.Tile)}
		rules.Rules = append(rules.Rules, TerrainRule{
			ID: uint32(i + 1), Mode: TerrainMixed, IntGridValue: p.Value,
			RequiredMask: NeighborMask8(p.Required), ForbiddenMask: NeighborMask8(p.Forbidden),
			Outputs: []WeightedCandidate{{Ref: output}},
		})
	}
	var edits []CellEdit
	for _, cell := range slices.SortedFunc(maps.Keys(grid), compareCellCoord) {
		value := grid[cell]
		if locks[cell] || value == 0 {
			continue
		}
		mask := SampleNeighborMask8(grid, cell, value)
		next, ok := matchTerrainCell(&rules, rules.Rules, cell, value, mask)
		if !ok {
			return nil, TerrainMissingDiag{Code: CodeMissingTerrain, Cell: cell, IntGridValue: value, Mask: mask}
		}
		before := layer.GetCell(cell)
		if collect && next != before {
			edits = append(edits, CellEdit{Cell: cell, Before: before, After: next})
		}
	}
	return edits, nil
}

// PrepareTerrainLine stages a complete logical stroke and its visual terrain.
// The caller publishes all three values in one document transaction.
func PrepareTerrainLine(tm *Tilemap2D, from, to CellCoord, value int32) (string, TileBake, error) {
	const maxCells = 65536
	dx, dy := int64(to.X)-int64(from.X), int64(to.Y)-int64(from.Y)
	if max(dx, -dx, dy, -dy) >= maxCells {
		return "", TileBake{}, fmt.Errorf("terrain stroke exceeds %d cells", maxCells)
	}
	grid, err := tm.IntGridMapChecked()
	if err != nil {
		return "", TileBake{}, err
	}
	if len(grid) > maxCells {
		return "", TileBake{}, fmt.Errorf("IntGrid exceeds %d cells", maxCells)
	}
	staged := make(map[CellCoord]int32, len(grid))
	maps.Copy(staged, grid)
	for _, cell := range BresenhamLine(from, to, nil) {
		if value == 0 {
			delete(staged, cell)
		} else {
			staged[cell] = value
			if len(staged) > maxCells {
				return "", TileBake{}, fmt.Errorf("IntGrid exceeds %d cells", maxCells)
			}
		}
	}
	data := EncodeIntGrid(staged)
	bake, err := PrepareTerrainGrid(tm, data)
	if err != nil {
		return "", TileBake{}, err
	}
	return data, bake, nil
}

// PrepareTerrainBake prepares the visual chunks for callers that only store tile data.
func PrepareTerrainBake(tm *Tilemap2D) (string, error) {
	b, err := PrepareTerrainGrid(tm, tm.IntGridData)
	return b.Chunks, err
}

// PrepareTerrainGrid projects a staged IntGrid using the same patterns as validation.
// The caller commits both returned strings and the staged grid in one transaction.
func PrepareTerrainGrid(tm *Tilemap2D, gridData string) (TileBake, error) {
	if tm.Tileset.ID.IsZero() || len(tm.TerrainPatterns) == 0 {
		return TileBake{}, fmt.Errorf("choose a TileSet and add terrain patterns")
	}
	work, err := tm.EditableLayerCopy()
	if err != nil {
		return TileBake{}, err
	}
	current, err := tm.IntGridMapChecked()
	if err != nil {
		return TileBake{}, err
	}
	if EncodeIntGrid(current) != tm.IntGridData {
		return TileBake{}, fmt.Errorf("commit pending IntGrid edits before baking")
	}
	locks, err := tm.LockedMapChecked()
	if err != nil {
		return TileBake{}, err
	}
	stage := *tm
	stage.IntGridData = gridData
	stage.intGrid = cellDataCache[int32]{}
	edits, err := stage.terrainEdits(true)
	if err != nil {
		return TileBake{}, err
	}
	owner := NewTilemapLayer("Generated terrain", tm.GridSpec())
	// A sparse map can otherwise use an entire 32x32 chunk for each logical cell.
	if len(tm.TerrainBakeData) > 4<<20 {
		return TileBake{}, fmt.Errorf("terrain ownership exceeds 4 MiB")
	}
	if tm.TerrainBakeData != "" {
		var header [6]byte
		if len(tm.TerrainBakeData) < 8 {
			return TileBake{}, fmt.Errorf("truncated terrain ownership")
		}
		if _, err := base64.StdEncoding.Decode(header[:], []byte(tm.TerrainBakeData[:8])); err != nil {
			return TileBake{}, err
		}
		if binary.LittleEndian.Uint32(header[:4]) > 1024 {
			return TileBake{}, fmt.Errorf("terrain ownership exceeds 1024 chunks")
		}
	}
	if err := DecodeLayerChunks(owner, tm.TerrainBakeData); err != nil {
		return TileBake{}, err
	}
	grid, err := stage.IntGridMapChecked()
	if err != nil {
		return TileBake{}, err
	}
	for _, ch := range owner.ChunkCoords(nil) {
		for y := range ChunkSize {
			for x := range ChunkSize {
				cell := CellFromChunk(ch, x, y)
				old := owner.GetCell(cell)
				if old.IsEmpty() || grid[cell] != 0 || locks[cell] || work.GetCell(cell) != old {
					continue
				}
				work.SetCell(cell, CellValue{})
				owner.SetCell(cell, CellValue{})
			}
		}
	}
	for _, edit := range edits {
		old := owner.GetCell(edit.Cell)
		if !old.IsEmpty() && edit.Before != old {
			continue
		} // hand-edited or erased
		if old.IsEmpty() && !edit.Before.IsEmpty() {
			return TileBake{}, fmt.Errorf("cell (%d,%d) contains a different tile; lock it to keep it or clear it before baking", edit.Cell.X, edit.Cell.Y)
		}
		work.SetCell(edit.Cell, edit.After)
		owner.SetCell(edit.Cell, edit.After)
		if len(owner.chunks) > 1024 {
			return TileBake{}, fmt.Errorf("terrain ownership exceeds 1024 chunks")
		}
	}
	b := TileBake{Chunks: EncodeLayerChunks(work), Ownership: EncodeLayerChunks(owner)}
	if len(b.Ownership) > 4<<20 {
		return TileBake{}, fmt.Errorf("terrain ownership exceeds 4 MiB")
	}
	return b, nil
}
