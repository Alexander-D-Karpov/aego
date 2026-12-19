package gameui

import (
	"aego/core/mathx"
	"aego/format/uidoc"
	"aego/render/texture"
	"testing"
)

func TestNineSliceAtlas(t *testing.T) {
	var parts [9]imagePart
	src := texture.Region{W: 20, H: 16, UVMin: mathx.Vec2{X: .25, Y: .125}, UVMax: mathx.Vec2{X: .5, Y: .375}}
	a := uidoc.Appearance{ScaleMode: "nine", Slice: [4]int{4, 4, 6, 4}}
	for _, flip := range []bool{false, true} {
		a.FlipX, a.FlipY = flip, flip
		for _, sample := range []struct {
			size  float32
			count int
		}{{7, 4}, {31, 9}} {
			rect := mathx.Rect{X: 5, Y: 7, W: sample.size, H: sample.size}
			n := imageParts(&parts, src, rect, a, 1.25)
			if n != sample.count {
				t.Fatal("unexpected part count", n)
			}
			var area float32
			for i, p := range parts[:n] {
				r := p.rect
				if r.W <= 0 || r.H <= 0 || p.region.W == 0 || p.region.H == 0 {
					t.Fatal("empty part", i, p)
				}
				if (p.region.UVMax.X < p.region.UVMin.X) != flip || (p.region.UVMax.Y < p.region.UVMin.Y) != flip {
					t.Fatal("flip", i, p)
				}
				for _, v := range []mathx.Vec2{p.region.UVMin, p.region.UVMax} {
					if v.X <= src.UVMin.X || v.X >= src.UVMax.X || v.Y <= src.UVMin.Y || v.Y >= src.UVMax.Y {
						t.Fatal("atlas bleed", v)
					}
				}
				for _, prev := range parts[:i] {
					q := prev.rect
					if min(q.X+q.W, r.X+r.W) > max(q.X, r.X) && min(q.Y+q.H, r.Y+r.H) > max(q.Y, r.Y) {
						t.Fatal("overlap", r, q)
					}
				}
				area += r.W * r.H
			}
			if mathx.Abs(area-rect.W*rect.H) > .001 {
				t.Fatal("gap", area)
			}
		}
	}
	src.SourceW, src.SourceH, src.TrimX, src.TrimY = 28, 24, 4, 4
	if n := imageParts(&parts, src, mathx.Rect{W: 40, H: 48}, a, 1.25); n != 2 {
		t.Fatalf("trimmed parts %d", n)
	}
}

func TestImageModes(t *testing.T) {
	var dst [9]imagePart
	reg := texture.Region{W: 48, H: 24, UVMax: mathx.Vec2{X: 1, Y: 1}}
	for mode, expect := range map[string]mathx.Rect{
		"native": {X: 26, Y: 38, W: 48, H: 24}, "contain": {Y: 25, W: 100, H: 50},
		"cover": {X: -50, W: 200, H: 100}, "stretch": {W: 100, H: 100},
	} {
		if imageParts(&dst, reg, mathx.Rect{W: 100, H: 100}, uidoc.Appearance{ScaleMode: mode, PixelArt: true}, 1) != 1 || dst[0].rect != expect {
			t.Error(mode, dst[0])
		}
	}
}
