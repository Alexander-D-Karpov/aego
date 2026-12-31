package nineslice

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/render/texture"
)

func TestNineSliceAtlas(t *testing.T) {
	var parts [9]Part
	src := texture.Region{W: 20, H: 16, UVMin: mathx.Vec2{X: .25, Y: .125}, UVMax: mathx.Vec2{X: .5, Y: .375}}
	a := uidoc.Appearance{ScaleMode: "nine", Slice: [4]int{4, 4, 6, 4}}
	for _, flip := range []bool{false, true} {
		a.FlipX, a.FlipY = flip, flip
		for _, sample := range []struct {
			size  float32
			count int
		}{{7, 4}, {31, 9}} {
			rect := mathx.Rect{X: 5, Y: 7, W: sample.size, H: sample.size}
			n := Layout(&parts, src, rect, a, 1.25)
			if n != sample.count {
				t.Fatal("unexpected part count", n)
			}
			var area float32
			for i, p := range parts[:n] {
				r := p.Rect
				if r.W <= 0 || r.H <= 0 || p.Region.W == 0 || p.Region.H == 0 {
					t.Fatal("empty part", i, p)
				}
				if (p.Region.UVMax.X < p.Region.UVMin.X) != flip || (p.Region.UVMax.Y < p.Region.UVMin.Y) != flip {
					t.Fatal("flip", i, p)
				}
				for _, v := range []mathx.Vec2{p.Region.UVMin, p.Region.UVMax} {
					if v.X <= src.UVMin.X || v.X >= src.UVMax.X || v.Y <= src.UVMin.Y || v.Y >= src.UVMax.Y {
						t.Fatal("atlas bleed", v)
					}
				}
				for _, prev := range parts[:i] {
					q := prev.Rect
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
	if n := Layout(&parts, src, mathx.Rect{W: 40, H: 48}, a, 1.25); n != 2 {
		t.Fatalf("trimmed parts %d", n)
	}
}

func TestImageModesPreserveFittedEdge(t *testing.T) {
	var parts [9]Part
	for _, sample := range []struct {
		mode string
		w, h uint16
		want mathx.Rect
	}{
		{"contain", 14, 7, mathx.Rect{X: 2.5, Y: 4.5 + 7.75, W: 31, H: 15.5}},
		{"contain", 7, 14, mathx.Rect{X: 2.5 + 7.75, Y: 4.5, W: 15.5, H: 31}},
		{"cover", 14, 7, mathx.Rect{X: 2.5 - 15.5, Y: 4.5, W: 62, H: 31}},
		{"cover", 7, 14, mathx.Rect{X: 2.5, Y: 4.5 - 15.5, W: 31, H: 62}},
		{"cover", 7, 7, mathx.Rect{X: 2.5, Y: 4.5, W: 31, H: 31}},
	} {
		src := texture.Region{W: sample.w, H: sample.h}
		box := mathx.Rect{X: 2.5, Y: 4.5, W: 31, H: 31}
		if n := Layout(&parts, src, box, uidoc.Appearance{ScaleMode: sample.mode}, 1); n != 1 || parts[0].Rect != sample.want {
			t.Errorf("%s %dx%d: got %+v, want %+v", sample.mode, sample.w, sample.h, parts[0].Rect, sample.want)
		}
	}
}

func TestImageModes(t *testing.T) {
	var dst [9]Part
	reg := texture.Region{W: 48, H: 24, UVMax: mathx.Vec2{X: 1, Y: 1}}
	for mode, expect := range map[string]mathx.Rect{
		"native": {X: 26, Y: 38, W: 48, H: 24}, "contain": {Y: 25, W: 100, H: 50},
		"cover": {X: -50, W: 200, H: 100}, "stretch": {W: 100, H: 100},
	} {
		if Layout(&dst, reg, mathx.Rect{W: 100, H: 100}, uidoc.Appearance{ScaleMode: mode, PixelArt: true}, 1) != 1 || dst[0].Rect != expect {
			t.Error(mode, dst[0])
		}
	}
}
