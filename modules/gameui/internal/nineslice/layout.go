package nineslice

import (
	"math"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/render/texture"
)

type Part struct {
	Region texture.Region
	Rect   mathx.Rect
}

func cuts(start, width float32, before, after int, scale float32) [4]float32 {
	a, b := float32(before), float32(after)
	if a+b >= width && a+b > 0 {
		a = width * a / (a + b)
		b = width - a
	}
	snap := func(v float32) float32 {
		return max(start, min(start+width, float32(math.Round(float64(v*scale)))/scale))
	}
	x := snap(start + a)
	return [4]float32{start, x, max(x, snap(start+width-b)), start + width}
}

func Layout(dst *[9]Part, src texture.Region, box mathx.Rect, a uidoc.Appearance, scale float32) int {
	size := src.Size()
	if size.X <= 0 || size.Y <= 0 || box.W <= 0 || box.H <= 0 || scale <= 0 {
		return 0
	}
	l, t, r, b := a.Slice[0], a.Slice[1], a.Slice[2], a.Slice[3]
	if a.FlipX {
		src = src.FlippedX()
		l, r = r, l
	}
	if a.FlipY {
		src = src.FlippedY()
		t, b = b, t
	}
	n := 0
	emit := func(reg texture.Region, rect mathx.Rect) {
		if reg.W == 0 || reg.H == 0 || rect.W <= 0 || rect.H <= 0 {
			return
		}
		if !a.PixelArt {
			// Keep bilinear taps inside this sprite at the outer edges of an atlas region.
			limit := func(lo, hi *float32, outerLo, outerHi float32, count uint16) {
				step := (*hi - *lo) / float32(count)
				if *lo == outerLo && outerLo != 0 && outerLo != 1 {
					*lo += .5 * step
				}
				if *hi == outerHi && outerHi != 0 && outerHi != 1 {
					*hi -= .5 * step
				}
			}
			limit(&reg.UVMin.X, &reg.UVMax.X, src.UVMin.X, src.UVMax.X, reg.W)
			limit(&reg.UVMin.Y, &reg.UVMax.Y, src.UVMin.Y, src.UVMax.Y, reg.H)
		}
		dst[n] = Part{reg, rect}
		n++
	}
	if a.ScaleMode != "nine" {
		if a.ScaleMode == "native" || a.ScaleMode == "contain" || a.ScaleMode == "cover" {
			if a.ScaleMode != "native" {
				// Keep the fitted edge exact and round the other dimension once before centering.
				w, h := float64(size.X), float64(size.Y)
				if (float64(box.W)*h <= float64(box.H)*w) == (a.ScaleMode == "contain") {
					size.X, size.Y = box.W, float32(float64(box.W)*h/w)
				} else {
					size.X, size.Y = float32(float64(box.H)*w/h), box.H
				}
			}
			box.X += (box.W - size.X) / 2
			box.Y += (box.H - size.Y) / 2
			box.W, box.H = size.X, size.Y
		}
		emit(src, box)
		return n
	}
	w, h := int(size.X), int(size.Y)
	if l+r > w || t+b > h {
		return 0
	}
	sx, sy := [4]int{0, l, w - r, w}, [4]int{0, t, h - b, h}
	dx, dy := cuts(box.X, box.W, l, r, scale), cuts(box.Y, box.H, t, b, scale)
	for y := 0; y < 3; y++ {
		for x := 0; x < 3; x++ {
			reg := src.Sub(sx[x], sy[y], sx[x+1]-sx[x], sy[y+1]-sy[y])
			emit(reg, mathx.Rect{X: dx[x], Y: dy[y], W: dx[x+1] - dx[x], H: dy[y+1] - dy[y]})
		}
	}
	return n
}
