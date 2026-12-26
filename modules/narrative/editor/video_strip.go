package editor

import (
	"context"
	"fmt"
	"image"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/render/texture"
	"go.akarpov.ru/aego/ui/core"
)

type thumbnail struct {
	index int
	img   *image.RGBA
}

type movieStrip struct {
	source   asset.VideoSource
	cancel   context.CancelFunc
	ready    <-chan thumbnail
	textures [8]texture.FrameTexture
}

func (s *movieStrip) close() {
	if s.cancel != nil {
		s.cancel()
	}
	for i := range s.textures {
		s.textures[i].Close()
	}
	*s = movieStrip{}
}

func stripIndex(i, count, n int) int {
	if count < 2 {
		return 0
	}
	return int(int64(i) * int64(n-1) / int64(count-1))
}

func (s *movieStrip) prepare(count int) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	ready := make(chan thumbnail, 1)
	s.ready, s.cancel = ready, cancel
	go func(src asset.VideoSource) {
		defer close(ready)
		defer cancel()
		clip, closer, err := src.Open(ctx)
		if closer != nil {
			defer closer.Close()
		}
		if err != nil {
			return
		}
		for i := range count {
			if ctx.Err() != nil {
				return
			}
			img, err := clip.Decode(stripIndex(i, count, clip.Frames()))
			if err != nil {
				return
			}
			b := img.Bounds()
			step := (max(b.Dx(), b.Dy()) + 159) / 160
			small := image.NewRGBA(image.Rect(0, 0, max(b.Dx()/step, 1), max(b.Dy()/step, 1)))
			for y := range small.Rect.Dy() {
				for x := range small.Rect.Dx() {
					small.Set(x, y, img.At(b.Min.X+x*step, b.Min.Y+y*step))
				}
			}
			select {
			case ready <- thumbnail{i, small}:
			case <-ctx.Done():
				return
			}
		}
	}(s.source)
}

func (v *videoView) drawStrip(ui *core.Context, row mathx.Rect, c *matroska.Clip) {
	s := &v.strip
	if v.ed.Renderer == nil || s.source == nil {
		return
	}
	count := min(len(s.textures), c.Frames())
	if s.cancel == nil {
		s.prepare(count)
	}
	dev := v.ed.Renderer.Device()
	select {
	case t, ok := <-s.ready:
		if ok {
			s.textures[t.index].Upload(dev, t.img)
		} else {
			s.ready = nil
		}
	default:
	}
	for i := range count {
		r := cell(row, i, count)
		ui.Rect(r, ui.Theme.Panel)
		t := &s.textures[i]
		if t.Frame != nil && t.Upload(dev, t.Frame) {
			w, h := float32(t.Frame.Rect.Dx()), float32(t.Frame.Rect.Dy())
			size := min(r.W/w, r.H/h)
			ui.List().Texture(t.Region, mathx.Rect{X: r.X + (r.W-w*size)/2, Y: r.Y + (r.H-h*size)/2, W: w * size, H: h * size}, mathx.White)
		}
		id := ui.ID(fmt.Sprintf("video.thumb.%d", i))
		index := stripIndex(i, count, c.Frames())
		if ui.MouseOver(id, r) {
			ui.Rect(r, mathx.ColorRGB8(19, 22, 26))
			ui.Outline(r, ui.Theme.Accent)
			ui.TextIn(r, fmt.Sprintf("#%d", index+1), ui.Theme.Text, core.AlignCenter)
		} else if index == v.poster {
			ui.Outline(r, ui.Theme.TextDim)
		}
		if ui.Pressed(id, r) {
			v.step(index)
		}
	}
}
