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

func TestFitSameSizeInPaddedBuffer(t *testing.T) {
	outer := image.NewRGBA(image.Rect(0, 0, 4, 4))
	dst := outer.SubImage(image.Rect(1, 1, 3, 3)).(*image.RGBA)
	pix := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	for _, flip := range []bool{false, true} {
		Fit(dst, pix, 2, 2, flip)
		for y := range 4 {
			for x := range 4 {
				got := outer.RGBAAt(x, y)
				if !image.Pt(x, y).In(dst.Rect) {
					if got.R != 0 || got.A != 0 {
						t.Fatalf("outside at %d,%d: %v", x, y, got)
					}
					continue
				}
				row := y - 1
				if flip {
					row = 1 - row
				}
				i := 4 * (2*row + x - 1)
				wantA := pix[i+3]
				if flip {
					wantA = 255
				}
				if got.R != pix[i] || got.G != pix[i+1] || got.B != pix[i+2] || got.A != wantA {
					t.Fatal(flip, x, y, got)
				}
			}
		}
	}
}
