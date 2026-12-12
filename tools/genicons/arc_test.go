package main

import (
	"math"
	"os"
	"testing"
)

func TestParseSVGTimerArcAndHole(t *testing.T) {
	data, err := os.ReadFile("../../engine/res/icons/src/code.timer.svg")
	if err != nil {
		t.Fatal(err)
	}
	ic, err := parseSVG(data)
	if err != nil {
		t.Fatal(err)
	}
	img := raster(ic, 64)
	if img.AlphaAt(8*4, 3*4+2).A < 200 {
		t.Fatal("timer outline was not drawn")
	}
	if img.AlphaAt(5*4, 8*4).A > 10 {
		t.Fatal("timer interior was not cut out")
	}
	if img.AlphaAt(8*4, 6*4).A < 200 {
		t.Fatal("timer hand was not drawn")
	}
}

func TestParseArcVariants(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
		end  pt
	}{
		{"absolute", "M1 2 A5 3 30 0 1 8 9", pt{8, 9}},
		{"compact flags", "M1 2 A5 3 30 01 8 9", pt{8, 9}},
		{"relative large", "M1 2 a5 3 30 1 0 7 7", pt{8, 9}},
		{"zero radius", "M1 2 A0 3 0 0 1 8 9", pt{8, 9}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			segs, err := parsePath(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			last := segs[len(segs)-1]
			var end pt
			if last.kind == 'C' {
				end = last.p[2]
			} else {
				end = last.p[0]
			}
			if end != tc.end {
				t.Fatalf("arc endpoint = %+v, want %+v", end, tc.end)
			}
			for _, s := range segs {
				for _, p := range s.p {
					if math.IsNaN(p.x) || math.IsNaN(p.y) || math.IsInf(p.x, 0) || math.IsInf(p.y, 0) {
						t.Fatal("arc contains non-finite points")
					}
				}
			}
		})
	}
	if _, err := parsePath("M0 0 A1 1 0 2 0 1 1"); err == nil {
		t.Fatal("accepted an invalid arc flag")
	}
	segs, err := parsePath("M1 2 A5 5 0 0 1 1 2 L3 4")
	if err != nil || len(segs) != 2 || segs[1].p[0] != (pt{3, 4}) {
		t.Fatalf("coincident arc endpoints: %+v, %v", segs, err)
	}
}

func TestQuarterCircleArcControlPoints(t *testing.T) {
	segs, err := parsePath("M1 0 A1 1 0 0 1 0 1")
	if err != nil || len(segs) != 2 || segs[1].kind != 'C' {
		t.Fatalf("quarter-circle segments: %+v, %v", segs, err)
	}
	k := 4.0 / 3.0 * math.Tan(math.Pi/8)
	want := [3]pt{{1, k}, {k, 1}, {0, 1}}
	for i, p := range segs[1].p {
		if math.Abs(p.x-want[i].x) > 1e-12 || math.Abs(p.y-want[i].y) > 1e-12 {
			t.Fatalf("control point %d = %+v, want %+v", i, p, want[i])
		}
	}
}
