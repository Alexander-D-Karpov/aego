package capture

import (
	"context"
	"errors"
	"image"
	"io"

	"go.akarpov.ru/aego/format/matroska"
)

// Source owns a separate world. Render fills the entire picture and the interleaved sample interval.
type Source interface {
	Render(context.Context, Frame, *image.RGBA, []int16) error
}

type Sink interface {
	Frame(int64, image.Image) error
	Audio([]int16) error
	Close(int64) error
}

type Progress struct {
	Frames, Total int
	Samples       int64
}

func (p Plan) Encode(ctx context.Context, dst io.WriteSeeker, src Source, progress func(Progress)) error {
	if p.frames == 0 || src == nil {
		return ErrRange
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	w, err := matroska.NewWriter(dst, p.cfg.Format)
	if err != nil {
		return err
	}
	return p.Render(ctx, w, src, progress)
}

// Render reuses the caller-visible buffers. Sinks must consume each frame before returning.
func (p Plan) Render(ctx context.Context, sink Sink, src Source, progress func(Progress)) error {
	if p.frames == 0 || sink == nil || src == nil {
		return ErrRange
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	f := p.cfg.Format
	picture := image.NewRGBA(image.Rect(0, 0, f.Width, f.Height))
	capacity := int((int64(f.Rate)*int64(p.cfg.FPS.Den)+int64(p.cfg.FPS.Num)-1)/int64(p.cfg.FPS.Num)) + 2
	block := make([]int16, capacity*f.Channels)
	for i := 0; i < p.frames; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		row, err := p.Frame(i)
		if err != nil {
			return err
		}
		n := (row.EndSample - row.FirstSample) * int64(f.Channels)
		if n < 0 || n > int64(len(block)) {
			return errors.New("capture: audio interval exceeds the frame budget")
		}
		pcm := block[:n:n]
		clear(pcm)
		if err = src.Render(ctx, row, picture, pcm); err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = sink.Frame(row.PTS, picture); err != nil {
			return err
		}
		if n > 0 {
			if err = sink.Audio(pcm); err != nil {
				return err
			}
		}
		if progress != nil {
			progress(Progress{Frames: i + 1, Total: p.frames, Samples: row.EndSample - p.first})
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := sink.Close(p.duration); err != nil {
		return err
	}
	return ctx.Err()
}
