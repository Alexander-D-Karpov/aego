package recording

import (
	"image"
	"testing"
)

func TestFitBackbuffer(t *testing.T) {
	src := []byte{11, 12, 13, 0, 21, 22, 23, 0}
	dst := image.NewRGBA(image.Rect(0, 0, 4, 4))
	Fit(dst, src, 1, 2, true)
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			p := dst.RGBAAt(x, y)
			r := uint8(0)
			if x == 1 || x == 2 {
				r = 21
				if y >= 2 {
					r = 11
				}
			}
			if p.A != 255 || p.R != r {
				t.Fatal(x, y, p)
			}
		}
	}
	Fit(dst, src, 1, 2, false)
	if dst.RGBAAt(1, 0).R != 11 || dst.RGBAAt(1, 3).R != 21 {
		t.Fatal("render target inverted")
	}
}
