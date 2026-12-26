package tiles

import (
	"math"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
)

func TestSplitClosingPolygonEdgeKeepsStableVertexData(t *testing.T) {
	p := DefaultPolygonMesh2D()
	p.Vertices[3].Color = mathx.Color{R: 1, A: 1}
	p.NextVertexID = 20
	before := slices.Clone(p.Vertices)
	id, err := p.SplitEdge(4, 0.5)
	if err != nil || id != 20 || p.NextVertexID != 21 || !slices.Equal(before, p.Vertices[:4]) {
		t.Fatalf("split closing edge: %d %+v %v", id, p, err)
	}
	v := p.Vertices[4]
	if v.ID != 20 || v.UV != mathx.V2(0, 0.5) || v.Position != mathx.V2(-0.5, 0) || v.Color != before[3].Color.Lerp(before[0].Color, 0.5) {
		t.Fatalf("inserted vertex %+v", v)
	}
	p.NextVertexID = math.MaxInt32
	if _, err := p.SplitEdge(1, 0.5); err == nil || len(p.Vertices) != 5 || p.NextVertexID != math.MaxInt32 {
		t.Fatal("exhausted ID space changed the polygon")
	}
}

func TestAuthoredMeshDataUsesSourceGeometry(t *testing.T) {
	p := DefaultPolygonMesh2D()
	p.GenerateCollision = false
	p.Vertices[2].Position = mathx.V2(-0.2, 0)
	p.Vertices[2].Color = mathx.Color{R: 1, A: 1}
	d, err := polygonRenderData(&p)
	if err != nil || len(d.Indices) != 6 || d.Vertices[2].Color != p.Vertices[2].Color.PackRGBA8() || d.Vertices[2].UV != p.Vertices[2].UV {
		t.Fatalf("render concave polygon: %+v %v", d, err)
	}
	s := DefaultSplineMesh2D()
	s.Curve.Points[1].Position.X = 5
	strip, err := splineRenderData(&s)
	if err != nil || len(strip.Indices) != 16*6 || strip.Bounds.Max.X != 5 || strip.Vertices[len(strip.Vertices)-1].UV.X != 6 {
		t.Fatalf("render strip: bounds=%v indices=%d err=%v", strip.Bounds, len(strip.Indices), err)
	}
	s.GenerateCollision = false
	without, err := splineRenderData(&s)
	if err != nil || !slices.Equal(strip.Vertices, without.Vertices) || !slices.Equal(strip.Indices, without.Indices) {
		t.Fatal("collision setting changed the displayed ribbon")
	}
}
