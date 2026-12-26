//go:build !js

// Package recording publishes completed captures from engine-owned images and audio.
package recording

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"strconv"
	"time"

	"go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
	"go.akarpov.ru/aego/vfs/osfs"
)

func StartFile(ctx context.Context, dest string, cfg capture.Config, feed AudioFeed, now time.Duration) (*Live, error) {
	return start(ctx, func(ctx context.Context, encode func(io.WriteSeeker) error) error {
		return osfs.PublishFile(ctx, dest, func(f *os.File) error { return encode(f) })
	}, cfg, feed, now)
}

func SavePNG(ctx context.Context, dest string, picture image.Image) error {
	if picture == nil || picture.Bounds().Empty() {
		return capture.ErrFormat
	}
	return osfs.PublishFile(ctx, dest, func(f *os.File) error { return png.Encode(f, picture) })
}

func ExportMovie(ctx context.Context, dest string, p capture.Plan, src capture.Source, progress func(capture.Progress)) error {
	return osfs.PublishFile(ctx, dest, func(f *os.File) error { return p.Encode(ctx, f, src, progress) })
}

// ExportFrames writes a new directory containing ordered PNG files, absolute sample positions and optional PCM16.
func ExportFrames(ctx context.Context, dest string, p capture.Plan, src capture.Source, progress func(capture.Progress)) (err error) {
	if p.Frames() == 0 || src == nil {
		return capture.ErrRange
	}
	return osfs.PublishDirectory(ctx, dest, func(root *os.Root) error { return writeFrames(ctx, root, p, src, progress) })
}

type frames struct {
	dir   *os.Root
	plan  capture.Plan
	count int
	index *csv.Writer
	wav   *wav.PCM16
}

func writeFrames(ctx context.Context, dir *os.Root, p capture.Plan, src capture.Source, progress func(capture.Progress)) (err error) {
	index, err := dir.Create("frames.csv")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, index.Close()) }()
	s := &frames{dir: dir, plan: p, index: csv.NewWriter(index)}
	if err = s.index.Write([]string{"image", "pts_ns", "end_ns", "source_ticks", "first_sample", "end_sample"}); err != nil {
		return err
	}
	var sound *os.File
	if f := p.Config().Format; f.Channels > 0 {
		sound, err = dir.Create("soundtrack.wav")
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, sound.Close()) }()
		s.wav, err = wav.NewPCM16(sound, f.Rate, f.Channels, p.Samples())
		if err != nil {
			return err
		}
	}
	if err = p.Render(ctx, s, src, progress); err != nil {
		return err
	}
	if sound != nil {
		if err = sound.Sync(); err != nil {
			return err
		}
	}
	return index.Sync()
}

func (s *frames) Frame(pts int64, picture image.Image) error {
	row, err := s.plan.Frame(s.count)
	if err != nil || row.PTS != pts {
		return capture.ErrRange
	}
	name := fmt.Sprintf("frame-%07d.png", s.count)
	f, err := s.dir.Create(name)
	if err != nil {
		return err
	}
	if err = errors.Join(png.Encode(f, picture), f.Close()); err != nil {
		return err
	}
	s.count++
	end := s.plan.DurationNS()
	if s.count < s.plan.Frames() {
		next, err := s.plan.Frame(s.count)
		if err != nil {
			return err
		}
		end = next.PTS
	}
	return s.index.Write([]string{name, strconv.FormatInt(pts, 10), strconv.FormatInt(end, 10), strconv.FormatInt(int64(row.At), 10), strconv.FormatInt(row.FirstSample, 10), strconv.FormatInt(row.EndSample, 10)})
}

func (s *frames) Audio(pcm []int16) error {
	if s.wav == nil {
		return capture.ErrFormat
	}
	return s.wav.WriteFrames(pcm)
}

func (s *frames) Close(ns int64) error {
	if ns != s.plan.DurationNS() || s.count != s.plan.Frames() {
		return capture.ErrRange
	}
	s.index.Flush()
	if err := s.index.Error(); err != nil {
		return err
	}
	if s.wav != nil {
		return s.wav.Finish()
	}
	return nil
}
