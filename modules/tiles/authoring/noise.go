package authoring

import (
	"aego/core/ids"
	"aego/format/aetext"
	"aego/modules/tiles"
	"aego/scene/mutate"
)

// ElevationOps prepares one document transaction for the logical mask, visual tiles,
// profile, and ownership records. Locked and manually edited cells retain their values.
func ElevationOps(ref string, tm *tiles.Tilemap2D, profile ids.AssetID, r tiles.ElevationRecipe, values map[tiles.CellCoord]int32) ([]mutate.Op, error) {
	recipe, err := r.Encode()
	if err != nil {
		return nil, err
	}
	grid, owned, err := tiles.PrepareNoiseMask(tm, values)
	if err != nil {
		return nil, err
	}
	visual := tiles.TileBake{Chunks: tm.ChunkData, Ownership: tm.TerrainBakeData}
	if len(tm.TerrainPatterns) > 0 {
		visual, err = tiles.PrepareTerrainGrid(tm, grid)
		if err != nil {
			return nil, err
		}
	}
	if grid == tm.IntGridData && owned == tm.NoiseBakeData && recipe == tm.NoiseRecipe && profile == tm.NoiseProfile.ID && visual.Chunks == tm.ChunkData && visual.Ownership == tm.TerrainBakeData {
		return nil, nil
	}
	ops := []mutate.Op{
		mutate.SetValue(ref, tiles.NameTilemap+".noiseRecipe", aetext.String(recipe)),
		mutate.SetValue(ref, tiles.NameTilemap+".noiseProfile", aetext.AssetRef(profile.String())),
		mutate.SetValue(ref, tiles.NameTilemap+".intGridData", aetext.String(grid)),
		mutate.SetValue(ref, tiles.NameTilemap+".noiseBakeData", aetext.String(owned)),
	}
	if visual.Chunks != tm.ChunkData || visual.Ownership != tm.TerrainBakeData {
		ops = append(ops, mutate.TilemapChunkSet(ref, tiles.NameTilemap+".chunkData", visual.Chunks),
			mutate.SetValue(ref, tiles.NameTilemap+".terrainBakeData", aetext.String(visual.Ownership)))
	}
	return ops, nil
}
