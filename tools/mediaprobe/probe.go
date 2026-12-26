// Package main exercises both sides of the portable movie profile on a one-second impulse fixture.
package main

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"slices"

	"go.akarpov.ru/aego/format/matroska"
)

const (
	width    = 160
	height   = 90
	frames   = 30
	rate     = 48000
	samples  = rate / frames
	maxBytes = 4 << 20
)

type playback interface {
	present(index int, rgba []byte, pcm []int16) error
}

func transcode(src []byte, sink playback) ([]byte, error) {
	if len(src) > maxBytes {
		return nil, fmt.Errorf("fixture exceeds %d bytes", maxBytes)
	}
	m, err := matroska.Open(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		return nil, err
	}
	format := matroska.Format{Width: width, Height: height, Rate: rate, Channels: 2}
	if m.Format() != format || m.Duration() != matroska.Second || m.Frames() != frames || m.Samples() != rate {
		return nil, fmt.Errorf("unexpected fixture %+v, %d ns, %d frames, %d samples", m.Format(), m.Duration(), m.Frames(), m.Samples())
	}
	b := matroska.NewBuffer(maxBytes)
	w, err := matroska.NewWriter(b, format)
	if err != nil {
		return nil, err
	}
	pcm := make([]int16, 2*samples)
	rgba := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < frames; i++ {
		if m.FrameAt(m.PTS(i)) != i {
			return nil, fmt.Errorf("seek to frame %d failed", i)
		}
		pic, err := m.Decode(i)
		if err != nil {
			return nil, err
		}
		draw.Draw(rgba, rgba.Rect, pic, image.Point{}, draw.Src)
		n, err := m.ReadPCM(pcm, int64(i*samples))
		if n != samples || err != nil {
			return nil, fmt.Errorf("audio block %d: %d %v", i, n, err)
		}
		for j, y := range pcm {
			if (y > 1000) != (i == 3 && j < 2) {
				return nil, fmt.Errorf("impulse in block %d sample %d is %d", i, j/2, y)
			}
		}
		if sink != nil {
			if err = sink.present(i, rgba.Pix, pcm); err != nil {
				return nil, err
			}
		}
		if err = w.Frame(m.PTS(i), rgba); err != nil {
			return nil, err
		}
		if err = w.Audio(pcm); err != nil {
			return nil, err
		}
	}
	if err = w.Close(m.Duration()); err != nil {
		return nil, err
	}
	recorded, err := matroska.Open(bytes.NewReader(b.Bytes()), int64(len(b.Bytes())))
	if err != nil {
		return nil, err
	}
	if recorded.Format() != format || recorded.Duration() != m.Duration() || recorded.Frames() != frames || recorded.Samples() != rate {
		return nil, fmt.Errorf("output format or duration changed")
	}
	other := make([]int16, len(pcm))
	for i := frames - 1; i >= 0; i-- {
		if m.PTS(i) != recorded.PTS(i) {
			return nil, fmt.Errorf("timestamp changed at %d", i)
		}
		if _, err = recorded.Decode(i); err != nil {
			return nil, err
		}
		at := int64(i * samples)
		if _, err = m.ReadPCM(pcm, at); err != nil {
			return nil, err
		}
		if _, err = recorded.ReadPCM(other, at); err != nil {
			return nil, err
		}
		if !slices.Equal(pcm, other) {
			return nil, fmt.Errorf("PCM mismatch at frame %d", i)
		}
	}
	return b.Bytes(), nil
}
