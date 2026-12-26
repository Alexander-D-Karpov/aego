// Command offline exports a minute of numbered frames and synchronized stereo pulses.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"runtime"
	"time"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/render/recording"
)

type counter struct {
	total, worst time.Duration
}

func (c *counter) Render(_ context.Context, f capture.Frame, dst *image.RGBA, pcm []int16) error {
	start := time.Now()
	dark := image.NewUniform(color.RGBA{16, 34, 52, 255})
	gold := image.NewUniform(color.RGBA{238, 184, 87, 255})
	draw.Draw(dst, dst.Rect, dark, image.Point{}, draw.Src)
	for bit := range 11 {
		if f.Index&(1<<bit) != 0 {
			x := 96 + 100*bit
			draw.Draw(dst, image.Rect(x, 160, x+88, 428), gold, image.Point{}, draw.Src)
		}
	}
	x := 96 + f.Index%30*36
	draw.Draw(dst, image.Rect(x, 472, x+36, 560), gold, image.Point{}, draw.Src)
	if f.Index%30 == 0 {
		draw.Draw(dst, image.Rect(96, 616, 1184, 680), image.White, image.Point{}, draw.Src)
		pcm[0], pcm[1] = 18200, -15400
	}
	elapsed := time.Since(start)
	c.total += elapsed
	c.worst = max(c.worst, elapsed)
	return nil
}

func export(path string) error {
	p, err := capture.NewPlan(capture.Config{
		Format: matroska.Format{Width: 1280, Height: 720, Channels: 2, Rate: 48000},
		FPS:    media.Rate{Num: 30, Den: 1}, Out: 60 * media.Second,
	})
	if err != nil {
		return err
	}
	var src counter
	var done capture.Progress
	start := time.Now()
	if err = recording.ExportMovie(context.Background(), path, p, &src, func(row capture.Progress) { done = row }); err != nil {
		return err
	}
	elapsed := time.Since(start)
	if done.Frames != 1800 || done.Samples != 2880000 {
		return fmt.Errorf("incomplete export: %+v", done)
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Go string
		capture.Progress
		Elapsed, Draw, MaxDraw time.Duration
	}{runtime.Version(), done, elapsed, src.total, src.worst})
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: offline output.mkv")
		os.Exit(2)
	}
	if err := export(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
