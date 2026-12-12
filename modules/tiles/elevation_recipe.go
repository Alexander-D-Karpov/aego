package tiles

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"aego/core/noise"
)

// RegionElevationVersion prepares the logical grid whenever an instance is loaded.
const RegionElevationVersion = 3

// ElevationRecipe captures the field and the visible cell-center crop at bake time.
// Version 1 uses fixed thresholds. Versions 2 and 3 store the selected thresholds.
type ElevationRecipe struct {
	Version    int
	Config     noise.Config
	Grid       noise.Grid
	Z          float32
	Thresholds ElevationThresholds
}

func (r ElevationRecipe) validate() error {
	if r.Version < 1 || r.Version > RegionElevationVersion {
		return fmt.Errorf("unsupported elevation recipe version %d", r.Version)
	}
	if r.Version >= 2 && !r.Thresholds.Valid() || r.Version == 1 && r.Thresholds != (ElevationThresholds{}) {
		return fmt.Errorf("invalid elevation thresholds for recipe version %d", r.Version)
	}
	g := r.Grid
	if !g.Center || g.Width < 1 || g.Width > 256 || g.Height < 1 || g.Height > 256 {
		return noise.ErrSize
	}
	if g.X < -noise.MaxCell || g.Y < -noise.MaxCell || g.X > noise.MaxCell-int64(g.Width-1) || g.Y > noise.MaxCell-int64(g.Height-1) || math.IsNaN(float64(r.Z)) || math.Abs(float64(r.Z)) > noise.MaxCell {
		return noise.ErrCoordinates
	}
	return nil
}

// The wire seed is a decimal string, including when browser tools inspect the recipe.
type elevationWire struct {
	Version int
	noise.Config
	Seed       string
	Grid       noise.Grid
	Z          float32
	Thresholds *ElevationThresholds `json:",omitempty"`
}

func (r ElevationRecipe) Encode() (string, error) {
	if err := r.validate(); err != nil {
		return "", err
	}
	if _, err := r.prepare(); err != nil {
		return "", err
	}
	wire := elevationWire{Version: r.Version, Config: r.Config, Seed: strconv.FormatInt(r.Config.Seed, 10), Grid: r.Grid, Z: r.Z}
	if r.Version >= 2 {
		wire.Thresholds = &r.Thresholds
	}
	b, err := json.Marshal(wire)
	return string(b), err
}

func DecodeElevationRecipe(encoded string) (ElevationRecipe, error) {
	if len(encoded) > 4096 {
		return ElevationRecipe{}, noise.ErrSize
	}
	var w elevationWire
	if err := json.Unmarshal([]byte(encoded), &w); err != nil {
		return ElevationRecipe{}, err
	}
	seed, err := strconv.ParseInt(w.Seed, 10, 64)
	if err != nil {
		return ElevationRecipe{}, fmt.Errorf("invalid elevation recipe seed: %w", err)
	}
	w.Config.Seed = seed
	if (w.Version >= 2) != (w.Thresholds != nil) {
		return ElevationRecipe{}, fmt.Errorf("threshold configuration conflicts with elevation recipe version %d", w.Version)
	}
	r := ElevationRecipe{Version: w.Version, Config: w.Config, Grid: w.Grid, Z: w.Z}
	if w.Thresholds != nil {
		r.Thresholds = *w.Thresholds
	}
	if err := r.validate(); err != nil {
		return ElevationRecipe{}, err
	}
	_, err = r.prepare()
	return r, err
}

// Depth returns the canonical cell and local coordinate of the selected slice.
func (r ElevationRecipe) Depth() noise.Axis {
	z := float64(r.Z)
	base := math.Floor(z)
	return noise.Axis{Cell: int64(base), Local: z - base}
}

func (r ElevationRecipe) prepare() (noise.Sampler, error) {
	s, err := noise.Prepare(r.Config)
	if err == nil {
		err = s.ValidateGrid(r.Grid, r.Depth())
	}
	return s, err
}

// Generate reconstructs the mask from the captured settings, including unsaved profile edits.
func (r ElevationRecipe) Generate(ctx context.Context) (map[CellCoord]int32, error) {
	if err := r.validate(); err != nil {
		return nil, err
	}
	s, err := r.prepare()
	if err != nil {
		return nil, err
	}
	g := r.Grid
	buf := make([]float32, g.Width*g.Height)
	if r.Config.Dimensions == noise.D3 {
		err = s.FillSlice3D(ctx, buf, g, r.Depth())
	} else {
		err = s.Fill2D(ctx, buf, g)
	}
	if err != nil {
		return nil, err
	}
	thresholds := r.Thresholds
	if r.Version == 1 {
		thresholds = DefaultElevationThresholds()
	}
	out := make(map[CellCoord]int32, len(buf))
	for y := range g.Height {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for x := range g.Width {
			n := buf[y*g.Width+x]
			if r.Config.OutputRange == noise.Signed {
				n = .5 + .5*n
			}
			out[CellCoord{int32(g.X) + int32(x), int32(g.Y) + int32(y)}] = thresholds.Class(n)
		}
	}
	return out, nil
}
