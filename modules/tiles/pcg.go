package tiles

import (
	"context"
	"fmt"
	"math"

	"go.akarpov.ru/aego/asset"
)

type GeneratorAlgorithm string

const (
	GenBiomeNoise   GeneratorAlgorithm = "biome_noise"
	GenCellularCave GeneratorAlgorithm = "cellular_caves"
	GenRooms        GeneratorAlgorithm = "rooms_corridors"
)

type GeneratorRecipe struct {
	Algorithm   GeneratorAlgorithm
	Version     uint32
	WorldSeed   uint64
	Bounds      CellRect
	FillProb    float32 // e.g., 0.45 for cellular caves
	SmoothSteps int     // e.g., 4 for cellular caves
	WallValue   int32
	FloorValue  int32
	Noise       NoiseFieldRecipe
}

// ChunkSeed derives an order-independent seed for (worldSeed, chunkCoord, version).
func ChunkSeed(worldSeed uint64, ch ChunkCoord, version uint32) uint64 {
	h := worldSeed ^ (uint64(uint32(ch.X))*0x9e3779b97f4a7c15 + uint64(uint32(ch.Y))*0xbf58476d1ce4e5b9)
	h ^= uint64(version) * 0x94d049bb133111eb
	h = (h ^ (h >> 30)) * 0xbf58476d1ce4e5b9
	h = (h ^ (h >> 27)) * 0x94d049bb133111eb
	return h ^ (h >> 31)
}

func CellRandFloat(worldSeed uint64, c CellCoord, version, pass uint32) float32 {
	ch, lx, ly := SplitCell(c)
	base := ChunkSeed(worldSeed, ch, version)
	h := base ^ (uint64(lx*ChunkSize+ly)*0x517cc1b727220a95 + uint64(pass)*0x9e3779b97f4a7c15)
	h = (h ^ (h >> 30)) * 0xbf58476d1ce4e5b9
	h = (h ^ (h >> 27)) * 0x94d049bb133111eb
	h = h ^ (h >> 31)
	return float32(h>>40) / float32(1<<24)
}

// GenerateChunkIntGrid samples biome fields in global coordinates and uses a halo for cave smoothing.
func GenerateChunkIntGrid(ctx context.Context, recipe GeneratorRecipe, ch ChunkCoord, manualLocks map[CellCoord]bool) (map[CellCoord]int32, error) {
	for _, axis := range []int32{ch.X, ch.Y} {
		if axis < math.MinInt32/ChunkSize || axis > math.MaxInt32/ChunkSize {
			return nil, fmt.Errorf("invalid chunk coordinate %d", axis)
		}
	}
	if recipe.Algorithm == GenBiomeNoise {
		field, err := PrepareNoiseField(recipe.Noise)
		if err != nil {
			return nil, err
		}
		if ctx == nil {
			ctx = context.Background()
		}
		return field.IntGridChunk(ctx, recipe.Bounds, ch, manualLocks)
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	wall := recipe.WallValue
	if wall == 0 {
		wall = 1
	}
	floor := recipe.FloorValue
	if recipe.Version != 1 {
		return nil, fmt.Errorf("unsupported generator version %d", recipe.Version)
	}
	if recipe.Algorithm == GenRooms {
		return generateRooms(recipe, ch, manualLocks, wall), nil
	}
	if recipe.Algorithm != GenCellularCave || recipe.SmoothSteps < 0 || recipe.SmoothSteps > ChunkSize {
		return nil, fmt.Errorf("unsupported generator or smoothing budget")
	}
	halo := max(recipe.SmoothSteps, 1)
	prob := recipe.FillProb
	if prob <= 0 {
		prob = 0.45
	}

	// The halo and loop sentinels must also fit in signed cell coordinates.
	for _, axis := range []int32{ch.X, ch.Y} {
		start := int64(axis) * ChunkSize
		if start-int64(halo) < math.MinInt32 || start+ChunkSize+int64(halo) > math.MaxInt32 {
			return nil, fmt.Errorf("cave chunk exceeds coordinate range")
		}
	}
	minX := ch.X*ChunkSize - int32(halo)
	maxX := (ch.X+1)*ChunkSize - 1 + int32(halo)
	minY := ch.Y*ChunkSize - int32(halo)
	maxY := (ch.Y+1)*ChunkSize - 1 + int32(halo)

	w := int(maxX - minX + 1)
	h := int(maxY - minY + 1)
	cur := make([]int32, w*h)
	next := make([]int32, w*h)

	idx := func(x, y int32) int {
		return int(y-minY)*w + int(x-minX)
	}

	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			c := CellCoord{X: x, Y: y}
			if !recipe.Bounds.Contains(c) {
				cur[idx(x, y)] = wall
				continue
			}
			// Border of recipe bounds is solid wall
			if x == recipe.Bounds.MinX || x == recipe.Bounds.MaxX || y == recipe.Bounds.MinY || y == recipe.Bounds.MaxY {
				cur[idx(x, y)] = wall
				continue
			}
			if CellRandFloat(recipe.WorldSeed, c, recipe.Version, 0) < prob {
				cur[idx(x, y)] = wall
			} else {
				cur[idx(x, y)] = floor
			}
		}
	}

	// Cellular automata smoothing passes
	for step := range recipe.SmoothSteps {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		_ = step
		for y := minY + 1; y < maxY; y++ {
			for x := minX + 1; x < maxX; x++ {
				if x <= recipe.Bounds.MinX || x >= recipe.Bounds.MaxX || y <= recipe.Bounds.MinY || y >= recipe.Bounds.MaxY {
					next[idx(x, y)] = wall
					continue
				}
				walls := 0
				for dy := int32(-1); dy <= 1; dy++ {
					for dx := int32(-1); dx <= 1; dx++ {
						if dx == 0 && dy == 0 {
							continue
						}
						if cur[idx(x+dx, y+dy)] == wall {
							walls++
						}
					}
				}
				if walls > 4 {
					next[idx(x, y)] = wall
				} else if walls < 4 {
					next[idx(x, y)] = floor
				} else {
					next[idx(x, y)] = cur[idx(x, y)]
				}
			}
		}
		cur, next = next, cur
	}

	out := make(map[CellCoord]int32, CellsPerChunk)
	cMinX := ch.X * ChunkSize
	cMaxX := cMinX + ChunkSize - 1
	cMinY := ch.Y * ChunkSize
	cMaxY := cMinY + ChunkSize - 1
	for y := cMinY; y <= cMaxY; y++ {
		for x := cMinX; x <= cMaxX; x++ {
			c := CellCoord{X: x, Y: y}
			if !recipe.Bounds.Contains(c) {
				continue
			}
			if manualLocks != nil && manualLocks[c] {
				continue
			}
			out[c] = cur[idx(x, y)]
		}
	}
	return out, nil
}

// Room extents vary by district; the crossing corridors meet at its center.
func generateRooms(r GeneratorRecipe, ch ChunkCoord, locks map[CellCoord]bool, wall int32) map[CellCoord]int32 {
	out := make(map[CellCoord]int32)
	for ly := range ChunkSize {
		for lx := range ChunkSize {
			cell := CellFromChunk(ch, lx, ly)
			if !r.Bounds.Contains(cell) || locks[cell] {
				continue
			}
			district := CellCoord{X: FloorDiv(cell.X, 16), Y: FloorDiv(cell.Y, 16)}
			x, y := FloorMod(cell.X, 16)-8, FloorMod(cell.Y, 16)-8
			w := 2 + int32(4*CellRandFloat(r.WorldSeed, district, r.Version, 0))
			h := 2 + int32(4*CellRandFloat(r.WorldSeed, district, r.Version, 1))
			value := wall
			if (x == 0 || y == 0 || (x >= -w && x <= w && y >= -h && y <= h)) &&
				cell.X > r.Bounds.MinX && cell.X < r.Bounds.MaxX && cell.Y > r.Bounds.MinY && cell.Y < r.Bounds.MaxY {
				value = r.FloorValue
			}
			out[cell] = value
		}
	}
	return out
}

// PrepareCaveBake prepares a bounded editor operation without modifying the live layer.
func PrepareCaveBake(ctx context.Context, tm *Tilemap2D, seed int64, width, height int, tile asset.TileID) (string, error) {
	bake, err := PrepareOwnedCaveBake(ctx, tm, seed, width, height, tile)
	return bake.Chunks, err
}

type TileBake struct{ Chunks, Ownership string }

// PrepareOwnedCaveBake prepares scene tiles and their previous generated values for one transaction.
func PrepareOwnedCaveBake(ctx context.Context, tm *Tilemap2D, seed int64, width, height int, tile asset.TileID) (TileBake, error) {
	if width < 1 || height < 1 || width > 128 || height > 128 || tile == 0 || tm.Tileset.ID.IsZero() {
		return TileBake{}, fmt.Errorf("cave bake needs a tileset, a wall tile, and a region within 128x128")
	}
	layer, err := tm.EditableLayerCopy()
	if err != nil {
		return TileBake{}, err
	}
	locks, err := tm.LockedMapChecked()
	if err != nil {
		return TileBake{}, err
	}
	owned := NewTilemapLayer("Generated cave cells", tm.GridSpec())
	if len(tm.CaveBakeData) > 1<<20 {
		return TileBake{}, fmt.Errorf("cave ownership exceeds 1 MiB")
	}
	if err := DecodeLayerChunks(owned, tm.CaveBakeData); err != nil {
		return TileBake{}, err
	}
	for _, ch := range owned.ChunkCoords(nil) {
		if ch.X < 0 || ch.Y < 0 || ch.X >= 128/ChunkSize || ch.Y >= 128/ChunkSize {
			return TileBake{}, fmt.Errorf("invalid cave ownership region")
		}
		for y := range ChunkSize {
			for x := range ChunkSize {
				cell := CellFromChunk(ch, x, y)
				if cell.X < int32(width) && cell.Y < int32(height) {
					continue
				}
				old := owned.GetCell(cell)
				if !old.IsEmpty() && !locks[cell] && layer.GetCell(cell) == old {
					layer.SetCell(cell, CellValue{})
					owned.SetCell(cell, CellValue{})
				}
			}
		}
	}
	recipe := GeneratorRecipe{Algorithm: GenCellularCave, Version: 1, WorldSeed: uint64(seed), Bounds: CellRect{MaxX: int32(width - 1), MaxY: int32(height - 1)}, FillProb: .45, SmoothSteps: 3, WallValue: 1}
	wall := CellValue{Ref: TileRef{Tileset: tm.Tileset.ID, Tile: tile}}
	for cy := int32(0); cy <= recipe.Bounds.MaxY/ChunkSize; cy++ {
		for cx := int32(0); cx <= recipe.Bounds.MaxX/ChunkSize; cx++ {
			ch := ChunkCoord{X: cx, Y: cy}
			grid, err := GenerateChunkIntGrid(ctx, recipe, ch, locks)
			if err != nil {
				return TileBake{}, err
			}
			for y := range ChunkSize {
				for x := range ChunkSize {
					cell := CellFromChunk(ch, x, y)
					value, ok := grid[cell]
					if !ok {
						continue
					}
					next := CellValue{}
					if value == recipe.WallValue {
						next = wall
					}
					if current, old := layer.GetCell(cell), owned.GetCell(cell); current != old {
						continue
					}
					layer.SetCell(cell, next)
					owned.SetCell(cell, next)
				}
			}
		}
	}
	return TileBake{Chunks: EncodeLayerChunks(layer), Ownership: EncodeLayerChunks(owned)}, nil
}
