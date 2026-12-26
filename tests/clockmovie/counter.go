// Package clockmovie supplies the same offline picture and PCM signals to native and web tests.
package clockmovie

import (
	"context"
	"image"
	"image/color"
	"image/draw"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/format/matroska"
)

type Counter struct{}

func (Counter) Render(_ context.Context, row capture.Frame, img *image.RGBA, pcm []int16) error {
	put := func(x, y, w, h int, c color.RGBA) {
		draw.Draw(img, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{}, draw.Src)
	}
	put(0, 0, 160, 90, color.RGBA{16, 34, 52, 255})
	put(0, 76, 160, 14, color.RGBA{21, 153, 124, 255})
	for bit := range 9 {
		if row.Index&(1<<bit) != 0 {
			put(8+bit*16, 8, 12, 12, color.RGBA{238, 184, 87, 255})
		}
	}
	put(4+row.Index%144, 58, 10, 10, color.RGBA{93, 179, 238, 255})
	for _, sec := range []int64{1, 5, 9} {
		at := sec * 48000
		if row.FirstSample <= at && at < row.EndSample {
			put(74, 38, 12, 12, color.RGBA{255, 255, 255, 255})
			pcm[2*(at-row.FirstSample)] = 18200
			pcm[2*(at-row.FirstSample)+1] = -15400
		}
	}
	return nil
}

func Config() capture.Config {
	return capture.Config{Format: matroska.Format{Width: 160, Height: 90, Channels: 2, Rate: 48000}, FPS: media.Rate{Num: 30, Den: 1}, Out: 10 * media.Second}
}
