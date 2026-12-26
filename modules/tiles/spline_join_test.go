package tiles

import (
	"math"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
)

func TestClosedSplineMiterAndCollisionSeam(t *testing.T) {
	s := SplineMesh2D{Width: 2, MiterLimit: 2, GenerateCollision: true,
		Curve: Curve2D{Closed: true, Subdivisions: 1, Points: []BezierPoint{
			{Position: mathx.V2(0, 0)}, {Position: mathx.V2(8, 0)}, {Position: mathx.V2(8, 8)}, {Position: mathx.V2(0, 8)},
		}},
	}
	v, uv, quads, err := s.BuildSplineStrip()
	if err != nil || len(v) != 10 || len(quads) != 4 {
		t.Fatalf("unexpected closed strip: vertices=%d quads=%d err=%v", len(v), len(quads), err)
	}
	if v[0].Sub(mathx.V2(1, 1)).Len() > 1e-5 || v[0] != v[8] || v[1] != v[9] || uv[8].X != 32 {
		t.Fatalf("closed join: %v and %v, UV %v", v[:2], v[8:], uv[8:])
	}
	for _, pt := range v[:2] {
		for _, i := range []int{0, 3} {
			found := false
			for _, corner := range quads[i] {
				if corner == pt {
					found = true
				}
			}
			if !found {
				t.Fatalf("collision quad %d misses seam vertex %v", i, pt)
			}
		}
	}
	s.MiterLimit = 1
	v, _, _, err = s.BuildSplineStrip()
	if err != nil || math.Abs(float64(v[0].Len()-1)) > 1e-5 {
		t.Fatalf("limited join: %v, %v", v, err)
	}
	if s.Curve.SplitSegment(0, float32(math.NaN())) || len(s.Curve.Points) != 4 {
		t.Fatal("non-finite split changed the curve")
	}
}

func TestSplineRejectsOversizedAndInvalidCurves(t *testing.T) {
	s := DefaultSplineMesh2D()
	s.Curve.Points = make([]BezierPoint, 513)
	s.Curve.Subdivisions = 128
	rejected := func(reason string) {
		t.Helper()
		v, uv, q, err := s.BuildSplineStrip()
		if err == nil || v != nil || uv != nil || q != nil || s.Curve.Length() != 0 {
			t.Fatalf("accepted %s", reason)
		}
	}
	rejected("excess samples")
	if cap(s.Curve.arcSamples) != 0 {
		t.Fatal("oversized sampling allocated a cache")
	}
	s.Curve.Points = s.Curve.Points[:2]
	s.Curve.Touch()
	rejected("zero length")
	s.Curve.Points[1].Position.X = float32(math.Inf(1))
	s.Curve.Touch()
	rejected("non-finite position")
	s.Curve.Points[1].Position.X = 1
	s.Curve.Touch()
	if _, _, _, err := s.BuildSplineStrip(); err != nil {
		t.Fatal("repair failed", err)
	}
}

func TestSplineDuplicateSamplesAndReversal(t *testing.T) {
	s := DefaultSplineMesh2D()
	s.Curve.Subdivisions = 1
	s.Curve.Points = []BezierPoint{{}, {}, {Position: mathx.V2(4, 0)}}
	v, _, q, err := s.BuildSplineStrip()
	if err != nil || len(v) != 4 || len(q) != 1 {
		t.Fatalf("repeated point: %d vertices, %d quads, %v", len(v), len(q), err)
	}
	s.Curve.Points = append(s.Curve.Points, BezierPoint{})
	s.Curve.Touch()
	v, uv, q, err := s.BuildSplineStrip()
	if err == nil || v != nil || uv != nil || q != nil {
		t.Fatal("folded collision strip produced partial geometry")
	}
}

func TestSplitMirroredCurvePreservesNeighboringHandles(t *testing.T) {
	c := DefaultSplineMesh2D().Curve
	a, b := c.Points[0], c.Points[1]
	p0, p1, p2, p3 := c.SegmentPoints(0)
	if !c.SplitSegment(0, .25) {
		t.Fatal("split rejected")
	}
	if c.Points[0].In != a.In || c.Points[2].Out != b.Out || c.Points[0].Mode != TangentAligned || c.Points[2].Mode != TangentAligned {
		t.Fatal("split damaged a neighboring handle or retained an invalid mirror constraint")
	}
	for i := 0; i <= 32; i++ {
		u := float32(i) / 32
		seg, local := 0, u/.25
		if u > .25 {
			seg, local = 1, (u-.25)/.75
		}
		q0, q1, q2, q3 := c.SegmentPoints(seg)
		if EvalCubicBezier(q0, q1, q2, q3, local).Sub(EvalCubicBezier(p0, p1, p2, p3, u)).Len() > 1e-6 {
			t.Fatalf("curve moved at %g", u)
		}
	}
}

func TestCurveCacheFollowsAuthoredFields(t *testing.T) {
	c := DefaultSplineMesh2D().Curve
	c.Length()
	previous := c
	c.Points = slices.Clone(c.Points)
	c.Points[1].Position.X = 3
	if got := c.Length(); math.Abs(float64(got-4)) > 1e-5 {
		t.Fatalf("edited length %v", got)
	}
	if got, _ := previous.SampleByDistance(100); got.X != 1 {
		t.Fatalf("cache edit changed original endpoint %v", got)
	}
	c.Subdivisions = 1
	c.Length()
	if len(c.arcSamples) != 2 {
		t.Fatal("subdivision edit left the old samples")
	}
	c.Closed = true
	if got := c.Length(); got != 8 {
		t.Fatalf("closed length %v", got)
	}
}
