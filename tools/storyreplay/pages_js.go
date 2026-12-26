package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"syscall/js"
	"time"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/render/texture"
	"go.akarpov.ru/aego/runtime/player"
)

type pageResult struct {
	playerStats
	Renderer, Go        string
	Bytes, DurationNS   int64
	Frames              int
	Cancelled           bool
	WorkerFailure       string
	Fallback, Recovered int
	Seeks, Audio        []int
}

func pagedMovie(b *player.Bundle, partial bool) ([]byte, error) {
	p, err := player.Open(player.Config{Bundle: b, NoProfile: true, FrameTime: 1.0 / 60, Seed: 42, Logger: log.Nop()})
	if err != nil {
		return nil, err
	}
	defer p.Close()
	info := pageResult{Go: runtime.Version(), Renderer: p.Engine.Caps().Renderer}
	info.OS, info.Arch = runtime.GOOS, runtime.GOARCH
	for range 3 {
		if !p.Step() {
			return nil, fmt.Errorf("player stopped before seek")
		}
		info.Draws += uint64(p.Engine.Stats().DrawCalls)
		info.Instances += uint64(p.Renderer.Stats().Instances)
		yieldFrame()
	}
	id, err := ids.ParseAssetID("1529ebb1b87f47ef9a223f479723fc71")
	if err != nil {
		return nil, err
	}
	source, err := p.Loader.Video(id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	phase := func(name string) { js.Global().Set("pagePhase", name) }
	phase("index")
	clip, closer, err := source.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer closer.Close()
	info.Frames, info.DurationNS, info.Bytes = clip.Frames(), clip.Duration(), source.Size()
	if info.Frames != 2400 || info.DurationNS != 600*matroska.Second || clip.Format() != (matroska.Format{Width: 160, Height: 90, Rate: 8000, Channels: 1}) {
		return nil, fmt.Errorf("wrong long movie: %+v", info)
	}
	if partial {
		phase("cancel")
		result := make(chan error, 1)
		go func() { _, err := clip.Decode(600); result <- err }()
		for !js.Global().Get("firstChunk").Truthy() {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case err := <-result:
				return nil, fmt.Errorf("read completed before cancellation: %v", err)
			default:
				yieldFrame()
			}
		}
		if err := closer.Close(); err != nil {
			return nil, err
		}
		if err := <-result; !errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("seek not cancelled: %v", err)
		}
		info.Cancelled = true
		phase("reopen")
		clip, closer, err = source.Open(ctx)
		if err != nil {
			return nil, err
		}
		defer closer.Close()
		phase("broken")
		if _, err := clip.Decode(600); err == nil || errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("lost transfer did not fail independently: %v", err)
		}
	}
	for n, i := range []int{600, 600, 2399, 0, 1200, 1800, 2000, 600, 600} {
		phase(fmt.Sprintf("seek-%d", n))
		if clip.FrameAt(int64(i)*matroska.Second/4) != i {
			return nil, fmt.Errorf("wrong PTS for %d", i)
		}
		img, err := clip.Decode(i)
		if err != nil {
			return nil, fmt.Errorf("seek to %d: %w", i, err)
		}
		frame := 0
		for bit := range 12 {
			red, _, _, _ := img.At(12+12*bit, 42).RGBA()
			if red >= 128<<8 {
				frame |= 1 << bit
			}
		}
		var pulse [2]int16
		count, err := clip.ReadPCM(pulse[:], int64(i)*2000)
		if err != nil || count != 2 || int(pulse[0]) != 2000+i || pulse[1] != 0 || frame != i {
			return nil, fmt.Errorf("frame %d, wanted %d, PCM %v: %v", frame, i, pulse, err)
		}
		info.Seeks = append(info.Seeks, frame)
		info.Audio = append(info.Audio, int(pulse[0]))
	}
	if partial {
		phase("worker-init")
		var worker matroska.Player
		defer worker.Close()
		var screen texture.FrameTexture
		defer screen.Close()
		wait := func(want matroska.Phase) error {
			for {
				st := worker.Poll()
				if st.Phase == want {
					return nil
				}
				if st.Err != nil {
					return st.Err
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				yieldFrame()
			}
		}
		frameNumber := func() (int, error) {
			pic := worker.Picture()
			if !screen.Upload(p.Engine.GPU(), pic.Pixels) {
				return 0, fmt.Errorf("no worker output: %v", worker.Status())
			}
			var pixels [160 * 90 * 4]byte
			if err := p.Engine.GPU().ReadPixels(screen.Region.Texture, 0, 0, 160, 90, pixels[:]); err != nil {
				return 0, err
			}
			value := 0
			for i := range 12 {
				if pixels[(45*160+12+12*i)*4] >= 128 {
					value |= 1 << i
				}
			}
			return value, nil
		}
		for _, fail := range []bool{true, false} {
			if err := worker.Prepare(ctx, source, 6*time.Second); err != nil {
				return nil, err
			}
			if err := wait(matroska.Ready); err != nil {
				return nil, err
			}
			if fail {
				phase("worker-broken")
			} else {
				phase("worker-retry")
			}
			if !worker.SeekNS(887 * matroska.Second / 4) {
				return nil, fmt.Errorf("worker refused seek")
			}
			if fail {
				if err := wait(matroska.Failed); err != nil {
					return nil, err
				}
				st := worker.Profile()
				if st.Err == nil || st.ImageBytes != 160*90*4 || st.InFlight != 0 || worker.Clip() != nil || worker.Picture().Index != -1 || worker.Play() {
					return nil, fmt.Errorf("failed reader retained playback: %+v", st)
				}
				info.WorkerFailure = st.Err.Error()
				info.Fallback, err = frameNumber()
				if err != nil || info.Fallback != 26 {
					return nil, fmt.Errorf("poster %d: %v", info.Fallback, err)
				}
				phase("worker-reopen")
			} else {
				if err := wait(matroska.Ready); err != nil {
					return nil, err
				}
				info.Recovered, err = frameNumber()
				if err != nil || info.Recovered != 887 || worker.Picture().Index != 887 {
					return nil, fmt.Errorf("recovery %d: %v", info.Recovered, err)
				}
			}
		}
	}
	return json.Marshal(info)
}
