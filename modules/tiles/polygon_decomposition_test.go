package tiles

import (
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
)

func TestConcaveCollisionAcrossCoordinateScales(t *testing.T) {
	for _, cfg := range []struct{ origin, size float32 }{{0, 1.0 / 65536}, {32768, 1.0 / 64}} {
		base := []mathx.Vec2{{}, {X: 3}, {X: 3, Y: 1}, {X: 1, Y: 1}, {X: 1, Y: 3}, {Y: 3}}
		slices.Reverse(base)
		var polygon PolygonMesh2D
		for i, v := range base {
			position := mathx.V2(cfg.origin, cfg.origin).Add(v.Scale(cfg.size))
			polygon.Vertices = append(polygon.Vertices, PolygonVertex{ID: int32(i + 1), Position: position})
		}
		pieces, err := polygon.CollisionPieces()
		if err != nil || len(pieces) != len(base)-2 {
			t.Fatalf("origin=%g: got %d collision pieces, %v", cfg.origin, len(pieces), err)
		}
		var area float64
		for _, piece := range pieces {
			a, b := piece[1].Sub(piece[0]), piece[2].Sub(piece[0])
			twice := float64(a.X)*float64(b.Y) - float64(a.Y)*float64(b.X)
			if twice <= 0 {
				t.Fatalf("clockwise or empty triangle %v", piece)
			}
			area += twice / 2
		}
		if want := 5 * float64(cfg.size) * float64(cfg.size); area != want {
			t.Fatalf("collision area %g, want %g", area, want)
		}
	}
}
