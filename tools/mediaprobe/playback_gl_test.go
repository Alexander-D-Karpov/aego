//go:build aego_gltest && linux && cgo && !aego_nonative

package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"runtime"
	"testing"

	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/gpu/gl33"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/sdl"
)

type glPlayback struct {
	device   *gl33.Device
	target   gpu.TextureHandle
	sound    *mix.Stream
	mixer    *mix.Mixer
	readback []byte
	in, out  []float32
	count    int
}

func (p *glPlayback) present(index int, pixels []byte, pcm []int16) error {
	if index != p.count {
		return fmt.Errorf("out of order frame %d", index)
	}
	p.count++
	if err := p.device.UpdateTextureRegion(p.target, gpu.TextureUpdate{Width: width, Height: height, Data: pixels}); err != nil {
		return err
	}
	if err := p.device.ReadPixels(p.target, 0, 0, width, height, p.readback); err != nil {
		return err
	}
	if !bytes.Equal(p.readback, pixels) {
		return fmt.Errorf("frame %d changed in texture", index)
	}
	for i, s := range pcm {
		p.in[i] = float32(s) / 32768
	}
	if p.sound.Ring.Write(p.in) != samples {
		return fmt.Errorf("audio overflow at %d", index)
	}
	if index == frames-1 {
		p.sound.SetEOF()
	}
	// The Hermite interpolator needs two future samples, so keep one packet queued.
	if index == 0 {
		return nil
	}
	if err := p.mixBlock(index - 1); err != nil {
		return err
	}
	if index == frames-1 {
		return p.mixBlock(index)
	}
	return nil
}

func (p *glPlayback) mixBlock(index int) error {
	p.mixer.Mix(p.out)
	for {
		event, ok := p.mixer.Events().Pop()
		if !ok {
			break
		}
		if event.Kind != mix.EvFinished {
			return fmt.Errorf("unexpected mixer event %d in block %d", event.Kind, index)
		}
	}
	for i, y := range p.out {
		if (y > 0.03) != (index == 3 && i < 2) || !(y >= 0 && y <= 1) {
			return fmt.Errorf("frame %d, sample %d, channel %d has level %g", index, i/2, i%2, y)
		}
	}
	return nil
}

func TestMovieTextureAndAudio(t *testing.T) {
	path := os.Getenv("AEGO_TEST_MOVIE")
	if path == "" {
		t.Skip("use the independent impulse fixture from the media probe")
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	host, err := sdl.New()
	if err != nil {
		t.Fatal(err)
	}
	defer host.Shutdown()
	window, err := host.CreateWindow(platform.WindowDesc{Width: width, Height: height, Title: "Movie playback", Hidden: true})
	if err != nil {
		t.Fatal(err)
	}
	defer window.Close()
	device, err := gl33.New(window.(*sdl.Window).GLProcAddress, gl33.Options{Debug: true})
	if err != nil {
		t.Fatal(err)
	}
	defer device.Close()
	target, err := device.CreateTexture(gpu.TextureDesc{Width: width, Height: height, Format: gpu.TexRGBA8})
	if err != nil {
		t.Fatal(err)
	}
	defer device.DestroyTexture(target)
	mixer, err := mix.New(mix.Config{SampleRate: rate, Channels: 2})
	if err != nil {
		t.Fatal(err)
	}
	sound := mix.NewStream(rate, 2, 4096)
	if !mixer.Play(mix.PlayParams{Stream: sound, Gain: 1}).Valid() {
		t.Fatal("missing voice")
	}
	p := glPlayback{device: device, target: target, mixer: mixer, sound: sound, readback: make([]byte, width*height*4), in: make([]float32, samples*2), out: make([]float32, samples*2)}
	movie, err := transcode(data, &p)
	if err != nil || p.count != frames {
		t.Fatal(p.count, err)
	}
	t.Logf("%s, %d frames, stereo impulse at %d, %d encoded bytes", device.Caps().Renderer, p.count, 3*samples, len(movie))
}
