package tiles

import (
	"maps"
	"math"
	"testing"

	"go.akarpov.ru/aego/core/noise"
)

func TestNoiseMaskOwnership(t *testing.T) {
	manual, erased, changed, obsolete, locked := CellCoord{X: -3, Y: 0}, CellCoord{X: -2, Y: 0}, CellCoord{X: -1, Y: 0}, CellCoord{X: 0, Y: 0}, CellCoord{X: 1, Y: 0}
	tm := Tilemap2D{IntGridData: EncodeIntGrid(map[CellCoord]int32{manual: 9}), LockedData: EncodeLockedCells(map[CellCoord]bool{locked: true})}
	area := map[CellCoord]int32{manual: 1, erased: 2, changed: 3, obsolete: 2, locked: 3}
	bake := func(cells map[CellCoord]int32) {
		t.Helper()
		grid, owned, err := PrepareNoiseMask(&tm, cells)
		if err != nil {
			t.Fatal(err)
		}
		tm.IntGridData, tm.NoiseBakeData = grid, owned
	}
	bake(area)
	if got := DecodeIntGrid(tm.IntGridData); !maps.Equal(got, map[CellCoord]int32{manual: 9, erased: 2, changed: 3, obsolete: 2}) {
		t.Fatal(got)
	}
	grid, owned := tm.IntGridData, tm.NoiseBakeData
	bake(area)
	if tm.IntGridData != grid || tm.NoiseBakeData != owned {
		t.Fatal("repeated bake changed data")
	}
	tm.IntGridData = EncodeIntGrid(map[CellCoord]int32{manual: 9, changed: 7, obsolete: 2})
	bake(nil)
	if got := DecodeIntGrid(tm.IntGridData); !maps.Equal(got, map[CellCoord]int32{manual: 9, changed: 7}) {
		t.Fatal(got)
	}
	bake(area)
	if got := DecodeIntGrid(tm.IntGridData); !maps.Equal(got, map[CellCoord]int32{manual: 9, changed: 7, obsolete: 2}) {
		t.Fatal(got)
	}
	grid, owned = tm.IntGridData, tm.NoiseBakeData
	if _, _, err := PrepareNoiseMask(&tm, map[CellCoord]int32{manual: 4}); err == nil || tm.IntGridData != grid || tm.NoiseBakeData != owned {
		t.Fatal("invalid class accepted or layer changed")
	}
}

func TestElevationClassThresholds(t *testing.T) {
	for _, c := range []struct {
		value float32
		want  int32
	}{
		{math.Nextafter32(.47, 0), 1}, {.47, 2}, {math.Nextafter32(.56, 0), 2}, {.56, 3},
	} {
		if got := ElevationClass(c.value); got != c.want {
			t.Fatalf("%v: got %d, want %d", c.value, got, c.want)
		}
	}
}

func TestElevationRecipeExactSeedAndSlice(t *testing.T) {
	for _, seed := range []int64{0, 1, -1, 9007199254740993, math.MinInt64, math.MaxInt64} {
		c := noise.Default()
		c.Seed, c.Dimensions = seed, noise.D3
		r := ElevationRecipe{Version: 1, Config: c, Grid: noise.Grid{X: -53, Y: -32, Width: 16, Height: 17, Center: true}, Z: -5.75}
		body, err := r.Encode()
		if err != nil {
			t.Fatal(err)
		}
		reopened, err := DecodeElevationRecipe(body)
		if err != nil || reopened != r {
			t.Fatalf("round trip: %v %v", reopened, err)
		}
		mask, err := reopened.Generate(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		s, err := noise.Prepare(c)
		if err != nil {
			t.Fatal(err)
		}
		for cell, class := range mask {
			n, err := s.SampleCell3(noise.Axis{Cell: int64(cell.X), Local: .5}, noise.Axis{Cell: int64(cell.Y), Local: .5}, noise.Axis{Cell: -6, Local: .25})
			if err != nil || class != ElevationClass(.5+.5*n) {
				t.Fatal(cell, n, class, err)
			}
		}
	}
}

func TestElevationRecipeCustomThresholds(t *testing.T) {
	thresholds := ElevationThresholds{.25, .75}
	for _, sample := range []struct {
		value float32
		class int32
	}{
		{math.Nextafter32(.25, 0), 1}, {.25, 2}, {math.Nextafter32(.75, 0), 2}, {.75, 3},
	} {
		if got := thresholds.Class(sample.value); got != sample.class {
			t.Fatalf("class(%g) = %d", sample.value, got)
		}
	}
	r := ElevationRecipe{Version: 2, Config: noise.Default(), Grid: noise.Grid{Width: 2, Height: 2, Center: true}}
	for _, invalid := range []ElevationThresholds{{.7, .3}, {-.1, .9}, {0, 1.1}, {0, float32(math.NaN())}} {
		r.Thresholds = invalid
		if _, err := r.Generate(t.Context()); err == nil {
			t.Fatalf("accepted %v", invalid)
		}
	}
	r.Thresholds = ElevationThresholds{}
	wire, err := r.Encode()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := DecodeElevationRecipe(wire)
	if err != nil {
		t.Fatal(err)
	}
	mask, err := parsed.Generate(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, class := range mask {
		if class != 3 {
			t.Fatalf("explicit zero thresholds lost: %v", mask)
		}
	}
}
