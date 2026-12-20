package recording

import (
	"image"
	"image/color"
	"image/draw"
)

// Fit letterboxes a resized target into the dimensions agreed at Start.
func Fit(dst *image.RGBA, src []byte, w, h int, backbuffer bool) {
	if dst == nil || w < 1 || h < 1 || h > len(src)/4/w {
		return
	}
	dw, dh := dst.Rect.Dx(), dst.Rect.Dy()
	if !backbuffer && dw == w && dh == h && dst.Stride == dw*4 {
		copy(dst.Pix, src)
		return
	}
	draw.Draw(dst, dst.Rect, image.NewUniform(color.RGBA{A: 255}), image.Point{}, draw.Src)
	xw, yh := min(dw, max(1, dh*w/h)), min(dh, max(1, dw*h/w))
	for y := range yh {
		sy := y * h / yh
		if backbuffer {
			sy = h - 1 - sy
		}
		row := src[4*sy*w:]
		line := dst.Pix[(y+(dh-yh)/2)*dst.Stride+4*((dw-xw)/2):]
		for x := range xw {
			i := x * w / xw * 4
			copy(line[x*4:x*4+4], row[i:i+4])
			if backbuffer {
				line[x*4+3] = 255
			}
		}
	}
}
