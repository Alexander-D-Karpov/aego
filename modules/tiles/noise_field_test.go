package tiles

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"math"
	"testing"

	"go.akarpov.ru/aego/core/noise"
)

func TestNoiseFieldChunks(t *testing.T) {
	ctx := context.Background()
	config := DefaultNoiseFieldRecipe(73)
	config.WorldSeed = -9007199254740993
	config.Moisture.Frequency = .051
	config.Density.Frequency = .11
	recipe := GeneratorRecipe{Algorithm: GenBiomeNoise, Bounds: CellRect{MinX: -35, MinY: -33, MaxX: 33, MaxY: 34}, Noise: config}
	field, err := PrepareNoiseField(config)
	if err != nil {
		t.Fatal(err)
	}
	locks := map[CellCoord]bool{{X: -32, Y: 32}: true}
	whole := map[CellCoord]int32{}
	h := sha256.New()
	for y := recipe.Bounds.MinY; y <= recipe.Bounds.MaxY; y++ {
		for x := recipe.Bounds.MinX; x <= recipe.Bounds.MaxX; x++ {
			c := CellCoord{X: x, Y: y}
			if locks[c] {
				continue
			}
			v, err := field.Sample(noise.Axis{Cell: int64(x), Local: .5}, noise.Axis{Cell: int64(y), Local: .5})
			if err != nil {
				t.Fatal(err)
			}
			whole[c] = int32(v.Biome) + 1
			h.Write([]byte{byte(whole[c])})
		}
	}
	const want = "aa54e91e2532eba97db9b053c96c6a4f85795461e065e540c681179afd25bd98"
	if got := fmt.Sprintf("%x", h.Sum(nil)); got != want {
		t.Errorf("map digest %s, want %s", got, want)
	}
	for _, order := range []int32{1, -1} {
		chunked := map[CellCoord]int32{}
		for i := int32(-2); i <= 1; i++ {
			for j := int32(-2); j <= 1; j++ {
				x, y := i, j
				if order < 0 {
					x, y = -1-x, -1-y
				}
				out, err := GenerateChunkIntGrid(ctx, recipe, ChunkCoord{X: x, Y: y}, locks)
				if err != nil {
					t.Fatal(err)
				}
				maps.Copy(chunked, out)
			}
		}
		if !maps.Equal(whole, chunked) {
			t.Fatal("chunked and whole maps differ")
		}
	}
}

func TestNoiseFieldThresholdOwnership(t *testing.T) {
	r := DefaultNoiseFieldRecipe(1)
	f, err := PrepareNoiseField(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		h, m float32
		want Biome
	}{
		{math.Nextafter32(r.Water, -1), r.Wet, BiomeWater},
		{r.Water, math.Nextafter32(r.Wet, -1), BiomeDryLand},
		{r.Water, r.Wet, BiomeWetLand},
		{math.Nextafter32(r.Mountain, -1), r.Wet, BiomeWetLand},
		{r.Mountain, 0, BiomeMountain},
	} {
		if got := f.biome(tc.h, tc.m); got != tc.want {
			t.Fatalf("biome %v, want %v", got, tc.want)
		}
	}
}
