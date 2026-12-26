package grid2d

import (
	"math"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
)

func TestCellCentersAndBoundaries(t *testing.T) {
	for _, proj := range []Projection{ProjOrtho, ProjDiamondIso} {
		g := GridSpec{Projection: proj, Origin: mathx.V2(-11, 3), CellSize: mathx.V2(16, 8)}
		for _, x := range []int32{-33, -32, -1, 0, 31, 32} {
			c := CellCoord{X: x, Y: -x}
			for _, p := range []mathx.Vec2{g.CellToLocal(c), g.CellCenterLocal(c)} {
				if got, ok := g.LocalToCellChecked(p); !ok || got != c {
					t.Fatalf("projection %d: %v returned %v, expected %v", proj, p, got, c)
				}
			}
		}
		if _, ok := g.WorldToCell(mathx.Mat3{}, mathx.Vec2{}); ok {
			t.Fatal("accepted singular owner")
		}
		if _, ok := g.LocalToCellChecked(mathx.V2(float32(math.Inf(1)), 0)); ok {
			t.Fatal("accepted non-finite position")
		}
	}
}
