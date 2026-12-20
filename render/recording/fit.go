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
	if dw == w && dh == h {
		// A native readback is bottom-up and its alpha channel is not defined.
		for y := range h {
			sy := y
			if backbuffer {
				sy = h - 1 - y
			}
			row := dst.Pix[y*dst.Stride : y*dst.Stride+4*w]
			copy(row, src[4*w*sy:])
			if backbuffer {
				for i := 3; i < len(row); i += 4 {
					row[i] = 255
				}
			}
		}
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
