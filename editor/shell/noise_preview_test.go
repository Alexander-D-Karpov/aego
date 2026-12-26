package shell

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/noise"
	"go.akarpov.ru/aego/gpu/null"
	"go.akarpov.ru/aego/modules/tiles"
)

func TestNoisePreviewDiscardsPartialGeneration(t *testing.T) {
	var v noisePreview
	c := noise.Default()
	v.advance(c)
	v.advance(c)
	if v.rows != 2*noisePreviewRows || v.err != nil {
		t.Fatalf("preview did not advance within the frame budget: rows=%d err=%v", v.rows, v.err)
	}
	c.Seed = -9007199254740993
	c.Dimensions = noise.D3
	v.depth = -1.25
	v.advance(c)
	if v.rows != noisePreviewRows || v.err != nil {
		t.Fatalf("preview retained the previous generation: rows=%d err=%v", v.rows, v.err)
	}
	for range noisePreviewSide / noisePreviewRows {
		v.advance(c)
	}
	if v.rows != noisePreviewSide || v.err != nil {
		t.Fatalf("preview did not complete: rows=%d err=%v", v.rows, v.err)
	}
	s, err := noise.Prepare(c)
	if err != nil {
		t.Fatal(err)
	}
	want := [noisePreviewSide * noisePreviewSide]float32{}
	g := noise.Grid{X: -noisePreviewSide / 2, Y: -noisePreviewSide / 2, Width: noisePreviewSide, Height: noisePreviewSide, Center: true}
	if err := s.FillSlice3D(context.Background(), want[:], g, noise.Axis{Cell: -2, Local: .75}); err != nil {
		t.Fatal(err)
	}
	if want != v.values {
		t.Fatal("preview contains samples from a stale generation")
	}
	c.AlgorithmVersion++
	v.advance(c)
	if v.rows != 0 || !errors.Is(v.err, noise.ErrVersion) {
		t.Fatalf("invalid profile did not invalidate preview: rows=%d err=%v", v.rows, v.err)
	}
}

func TestNoisePreviewRejectsLastRowBeforeSampling(t *testing.T) {
	v := noisePreview{panY: noise.MaxCell - 100}
	v.advance(noise.Default())
	if !errors.Is(v.err, noise.ErrCoordinates) || v.rows != 0 {
		t.Fatalf("out-of-range last row: error=%v completed rows=%d", v.err, v.rows)
	}
}

func TestNoisePreviewPaletteReusesTexture(t *testing.T) {
	device := null.New()
	v := noisePreview{device: device, panX: -32, panY: 12}
	c := noise.Default()
	for range noisePreviewSide / noisePreviewRows {
		v.advance(c)
	}
	if v.err != nil || v.rows != noisePreviewSide {
		t.Fatalf("preview sampling failed: %v", v.err)
	}
	p := previewPalette{water: mathx.Color{B: 1, A: 1}, land: mathx.Color{G: 1, A: 1}, high: mathx.Color{R: 1, A: 1}}
	if err := v.updateImage(p); err != nil {
		t.Fatal(err)
	}
	texture := v.image
	before := bytes.Clone(v.pixels)
	samples := v.values
	p.colored = true
	if err := v.updateImage(p); err != nil {
		t.Fatal(err)
	}
	if v.image != texture || bytes.Equal(before, v.pixels) || v.values != samples {
		t.Fatal("palette change did not recolor the existing field")
	}
	v.close()
	if _, ok := device.TextureInfo(texture); ok {
		t.Fatal("closed preview retained its texture")
	}
}

func TestNoisePreviewBakeMatchesVisibleSlice(t *testing.T) {
	v := noisePreview{panX: -57, panY: 39, depth: -1.75, zoom: 7}
	c := noise.Default()
	c.Seed, c.Dimensions = -9007199254740993, noise.D3
	for _, output := range []noise.OutputRange{noise.Signed, noise.Unit} {
		c.OutputRange = output
		for range noisePreviewSide / noisePreviewRows {
			v.advance(c)
		}
		if v.err != nil {
			t.Fatal(v.err)
		}
		mask := v.visibleMask()
		side := noisePreviewSide / int(v.zoom)
		if len(mask) != side*side {
			t.Fatal(len(mask))
		}
		s, err := noise.Prepare(c)
		if err != nil {
			t.Fatal(err)
		}
		for y := range side {
			for x := range side {
				cell := tiles.CellCoord{X: v.panX + int32(x-side/2), Y: v.panY + int32(y-side/2)}
				n, err := s.SampleCell3(noise.Axis{Cell: int64(cell.X), Local: .5}, noise.Axis{Cell: int64(cell.Y), Local: .5}, noise.Axis{Cell: -2, Local: .25})
				if err != nil {
					t.Fatal(err)
				}
				if output == noise.Signed {
					n = .5 + .5*n
				}
				if mask[cell] != tiles.ElevationClass(n) {
					t.Fatalf("cell %v: class %d for %v", cell, mask[cell], n)
				}
			}
		}
	}
}

func BenchmarkNoisePreview256(b *testing.B) {
	c := noise.Default()
	v := noisePreview{device: null.New()}
	defer v.close()
	p := previewPalette{colored: true, water: mathx.Color{B: 1, A: 1}, land: mathx.Color{G: 1, A: 1}, high: mathx.Color{R: 1, A: 1}}
	for range noisePreviewSide / noisePreviewRows {
		v.advance(c)
	}
	if v.err != nil {
		b.Fatal(v.err)
	}
	if err := v.updateImage(p); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		c.Seed++
		for range noisePreviewSide / noisePreviewRows {
			v.advance(c)
		}
		if v.err != nil {
			b.Fatal(v.err)
		}
		if err := v.updateImage(p); err != nil {
			b.Fatal(err)
		}
	}
}

func TestNoisePreviewFollowsSavedRecipeOnce(t *testing.T) {
	v := noisePreview{panX: -13, panY: 2, zoom: 3, depth: -4.25,
		thresholds: &tiles.ElevationThresholds{Water: .31, Mountain: .61}}
	cfg := noise.Default()
	cfg.Dimensions = noise.D3
	v.advance(cfg)
	recipe := v.visibleRecipe()
	wire, err := recipe.Encode()
	if err != nil {
		t.Fatal(err)
	}
	var reopened noisePreview
	reopened.followRecipe(wire)
	reopened.advance(cfg)
	if reopened.recipeErr != nil || reopened.visibleRecipe() != recipe {
		t.Fatalf("reopened crop differs: %+v, %v", reopened.visibleRecipe(), reopened.recipeErr)
	}
	reopened.panX++
	reopened.thresholds.Water = .4
	reopened.followRecipe(wire)
	if reopened.panX == v.panX || reopened.thresholds.Water != .4 {
		t.Fatal("redraw replaced the current edits")
	}
	reopened.followRecipe("")
	if reopened.effectiveThresholds() != tiles.DefaultElevationThresholds() {
		t.Fatal("unlinked profile retained previous thresholds")
	}
}
