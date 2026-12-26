package tiles

import (
	"context"
	"errors"

	"go.akarpov.ru/aego/core/noise"
)

const NoiseFieldVersion = 1

var ErrNoiseRecipe = errors.New("tiles: invalid noise recipe")

type Biome uint8

const (
	BiomeWater Biome = iota
	BiomeDryLand
	BiomeWetLand
	BiomeMountain
)

type NoiseFieldRecipe struct {
	Version                      uint32
	WorldSeed                    int64
	GeneratorID                  uint64
	Elevation, Moisture, Density noise.Config
	Water, Mountain, Wet         float32
}

func DefaultNoiseFieldRecipe(generatorID uint64) NoiseFieldRecipe {
	c := noise.Default()
	c.OutputRange = noise.Unit
	return NoiseFieldRecipe{Version: NoiseFieldVersion, GeneratorID: generatorID,
		Elevation: c, Moisture: c, Density: c, Water: .47, Mountain: .56, Wet: .50}
}

type NoiseField struct {
	height, moisture, density noise.Sampler
	water, mountain, wet      float32
}

type NoiseCell struct {
	Elevation, Moisture, Density float32
	Biome                        Biome
}

func PrepareNoiseField(r NoiseFieldRecipe) (NoiseField, error) {
	if r.Version != NoiseFieldVersion || r.GeneratorID == 0 || !(r.Water >= 0 && r.Water < r.Mountain && r.Mountain <= 1) || !(r.Wet >= 0 && r.Wet <= 1) {
		return NoiseField{}, ErrNoiseRecipe
	}
	f := NoiseField{water: r.Water, mountain: r.Mountain, wet: r.Wet}
	outputs := [...]*noise.Sampler{&f.height, &f.moisture, &f.density}
	for i, c := range [...]noise.Config{r.Elevation, r.Moisture, r.Density} {
		if c.Dimensions != noise.D2 || c.OutputRange != noise.Unit {
			return NoiseField{}, ErrNoiseRecipe
		}
		c.Seed = noise.DeriveSeed(r.WorldSeed, r.GeneratorID, uint64(i+1), r.Version) ^ c.Seed
		s, err := noise.Prepare(c)
		if err != nil {
			return NoiseField{}, err
		}
		*outputs[i] = s
	}
	return f, nil
}

func (f *NoiseField) biome(elevation, moisture float32) Biome {
	switch {
	case elevation < f.water:
		return BiomeWater
	case elevation >= f.mountain:
		return BiomeMountain
	case moisture < f.wet:
		return BiomeDryLand
	default:
		return BiomeWetLand
	}
}

// Sample samples global cells; use local=0 for shared vertices or local=.5 for centers.
func (f *NoiseField) Sample(x, y noise.Axis) (NoiseCell, error) {
	h, err := f.height.SampleCell2(x, y)
	if err != nil {
		return NoiseCell{}, err
	}
	m, err := f.moisture.SampleCell2(x, y)
	if err != nil {
		return NoiseCell{}, err
	}
	d, err := f.density.SampleCell2(x, y)
	if err != nil {
		return NoiseCell{}, err
	}
	return NoiseCell{h, m, d, f.biome(h, m)}, nil
}

func (f *NoiseField) IntGridChunk(ctx context.Context, bounds CellRect, chunk ChunkCoord, locks map[CellCoord]bool) (map[CellCoord]int32, error) {
	x, y := int64(chunk.X)*ChunkSize, int64(chunk.Y)*ChunkSize
	x0, y0 := max(x, int64(bounds.MinX)), max(y, int64(bounds.MinY))
	x1, y1 := min(x+ChunkSize-1, int64(bounds.MaxX)), min(y+ChunkSize-1, int64(bounds.MaxY))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if x0 > x1 || y0 > y1 {
		return nil, nil
	}
	for _, p := range [2][2]int64{{x0, y0}, {x1, y1}} {
		if _, err := f.Sample(noise.Axis{Cell: p[0], Local: .5}, noise.Axis{Cell: p[1], Local: .5}); err != nil {
			return nil, err
		}
	}
	out := make(map[CellCoord]int32, int((x1-x0+1)*(y1-y0+1)))
	for cy := y0; cy <= y1; cy++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for cx := x0; cx <= x1; cx++ {
			c := CellCoord{X: int32(cx), Y: int32(cy)}
			if locks[c] {
				continue
			}
			s, err := f.Sample(noise.Axis{Cell: cx, Local: .5}, noise.Axis{Cell: cy, Local: .5})
			if err != nil {
				return nil, err
			}
			out[c] = int32(s.Biome) + 1
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
