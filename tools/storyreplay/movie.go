package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"runtime"

	"go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/tests/clockmovie"
)

type movieStats struct {
	playerStats
	Renderer, Version, Go, SHA256 string
	Frames, Uploads, Seeks        int
	Samples, DurationNS, LastPTS  int64
	Pulses                        []int64
}

func recordClock(device gpu.Device, stats playerStats) ([]byte, error) {
	plan, err := capture.NewPlan(clockmovie.Config())
	if err != nil {
		return nil, err
	}
	buf := matroska.NewBuffer(8 << 20)
	err = plan.Encode(context.Background(), buf, clockmovie.Counter{}, func(p capture.Progress) {
		if p.Frames%10 == 0 {
			yieldFrame()
		}
	})
	if err != nil {
		return nil, err
	}
	data := buf.Bytes()
	report, err := verifyClock(device, stats, data)
	if err != nil {
		return nil, err
	}
	if err := publishMovie(data); err != nil {
		return nil, err
	}
	return report, nil
}

func verifyClock(device gpu.Device, stats playerStats, data []byte) ([]byte, error) {
	m, err := matroska.Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	f := m.Format()
	if f != clockmovie.Config().Format || m.Frames() != 300 || m.Samples() != 480000 || m.Duration() != 10*matroska.Second {
		return nil, fmt.Errorf("recorded %+v %d frames %d samples over %d ns", f, m.Frames(), m.Samples(), m.Duration())
	}
	result := movieStats{playerStats: stats, Renderer: "CPU", Go: runtime.Version(), SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Frames: m.Frames(), Samples: m.Samples(), DurationNS: m.Duration(), LastPTS: m.PTS(299)}
	var target gpu.TextureHandle
	if device != nil {
		result.Renderer, result.Version = device.Caps().Renderer, device.Caps().Version
		target, err = device.CreateTexture(gpu.TextureDesc{Width: f.Width, Height: f.Height, Format: gpu.TexRGBA8})
		if err != nil {
			return nil, err
		}
		defer device.DestroyTexture(target)
	}
	pic := image.NewRGBA(image.Rect(0, 0, f.Width, f.Height))
	out := make([]byte, len(pic.Pix))
	pcm := make([]int16, 3200)
	for i := range m.Frames() {
		pts := (int64(i)*matroska.Second + 15) / 30
		if m.PTS(i) != pts || m.FrameAt(pts) != i {
			return nil, fmt.Errorf("frame %d timing", i)
		}
		if n, err := m.ReadPCM(pcm, int64(i)*1600); err != nil || n != 1600 {
			return nil, fmt.Errorf("audio packet %d length %d: %v", i, n, err)
		}
		for j := 0; j < len(pcm); j += 2 {
			if pcm[j] != 0 || pcm[j+1] != 0 {
				if pcm[j] != 18200 || pcm[j+1] != -15400 {
					return nil, fmt.Errorf("unexpected audio %d/%d", i, j)
				}
				result.Pulses = append(result.Pulses, int64(i*1600+j/2))
			}
		}
	}
	if len(result.Pulses) != 3 || result.Pulses[0] != 48000 || result.Pulses[1] != 240000 || result.Pulses[2] != 432000 {
		return nil, fmt.Errorf("unexpected pulses %v", result.Pulses)
	}
	// Seek out of order, including the first, middle and last pictures and both neighbours of each flash.
	for _, i := range []int{0, 299, 150, 149, 151, 30, 29, 31, 270, 269, 271, 0} {
		idx := m.FrameAt(m.PTS(i))
		frame, err := m.Decode(idx)
		if err != nil {
			return nil, err
		}
		result.Seeks++
		draw.Draw(pic, pic.Rect, frame, image.Point{}, draw.Src)
		if device != nil {
			if err := device.UpdateTextureRegion(target, gpu.TextureUpdate{Width: f.Width, Height: f.Height, Data: pic.Pix}); err != nil {
				return nil, err
			}
			if err := device.ReadPixels(target, 0, 0, f.Width, f.Height, out); err != nil {
				return nil, err
			}
			for y := range f.Height {
				row := y
				if result.Renderer == "Canvas 2D" {
					row = f.Height - 1 - y
				}
				if !bytes.Equal(out[row*pic.Stride:(row+1)*pic.Stride], pic.Pix[y*pic.Stride:(y+1)*pic.Stride]) {
					return nil, fmt.Errorf("texture %d row %d mismatch on %s", i, y, result.Renderer)
				}
			}
			result.Uploads++
		}
		for bit := range 9 {
			if (pic.RGBAAt(14+16*bit, 14).R > 128) != (i&(1<<bit) != 0) {
				return nil, fmt.Errorf("counter at %d", i)
			}
		}
		if (pic.RGBAAt(80, 44).R > 200) != (i == 30 || i == 150 || i == 270) || pic.RGBAAt(99, 82).G < 112 || pic.RGBAAt(9+i%144, 63).B < 155 {
			return nil, fmt.Errorf("markers at %d", i)
		}
		yieldFrame()
	}
	return json.Marshal(result)
}
