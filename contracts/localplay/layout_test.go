package localplay

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
)

func TestOddViewportEdges(t *testing.T) {
	for _, size := range [][2]int{{1281, 721}, {721, 1281}, {500, 501}} {
		w, h := size[0], size[1]
		for _, mode := range []string{"vertical", "horizontal", "auto", "shared"} {
			for _, mask := range []uint8{1, 5, 9, 14, 15} {
				out, ok := Divide(mode, mask, w, h, Viewports{})
				if !ok {
					t.Fatal(mode, mask)
				}
				sum := 0
				for p, b := range out {
					if mask&(1<<p) == 0 {
						if b.W > 0 {
							t.Fatal("ghost", p)
						}
						continue
					}
					sum += int(b.W * b.H)
					for _, x := range []float32{b.X, b.X + b.W - 1} {
						for _, y := range []float32{b.Y, b.Y + b.H - 1} {
							if out.At(mathx.Vec2{X: x, Y: y}) != p {
								t.Fatal(mode, p, x, y, out)
							}
						}
					}
				}
				if sum != w*h || out.At(mathx.Vec2{X: float32(w)}) != -1 || out.At(mathx.Vec2{Y: float32(h)}) != -1 {
					t.Fatal(out)
				}
				if mask == 5 && w == 1281 && mode == "auto" && out[2].X != 640 {
					t.Fatal(out)
				}
			}
		}
	}
	a := Viewports{{W: .5, H: 1}, {X: .5, W: .5, H: 1}}
	if out, ok := Divide("manual", 3, 1281, 721, a); !ok || out[1].X != 640 {
		t.Fatal(out)
	}
	a[0].W = .501
	if _, ok := Divide("manual", 3, 1281, 721, a); ok {
		t.Fatal("overlap")
	}
}
