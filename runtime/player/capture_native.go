//go:build !js

package player

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"strings"
	"time"

	"go.akarpov.ru/aego/contracts/mixout"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/render/recording"
)

// CaptureOptions requests a new file. Width and Height default to the first presented frame.
type CaptureOptions struct {
	Path          string
	Width, Height int
	FPS, Seconds  int
	Audio         bool
	QuitAfter     bool
}

type captureState struct {
	request   *CaptureOptions
	epoch     time.Time
	live      *recording.Live
	still     chan error
	cancel    context.CancelFunc
	buffer    []byte
	status    recording.Status
	quitAfter bool
}

// StartCapture schedules a PNG or Matroska recording from the game thread.
func (p *Player) StartCapture(o CaptureOptions) error {
	if p.closed || p.cfg.Headless || p.Data == nil || !p.Data.Game.Window.AllowRecording {
		return errors.New("capture: enable recording in the project window settings and start a graphical session")
	}
	c := &p.capture
	if c.request != nil || c.still != nil || c.live != nil {
		return errors.New("capture: another capture is pending")
	}
	switch strings.ToLower(filepath.Ext(o.Path)) {
	case ".png", ".mkv":
	default:
		return errors.New("capture: expected a .png or .mkv path")
	}
	if o.FPS == 0 {
		o.FPS = 30
	}
	if o.Seconds == 0 {
		o.Seconds = 60
	}
	if (o.Width == 0) != (o.Height == 0) || o.Width < 0 || o.Height < 0 || o.Width > 4096 || o.Height > 4096 || o.FPS < 1 || o.FPS > 60 || o.Seconds < 1 || o.Seconds > 900 {
		return capture.ErrFormat
	}
	*c = captureState{request: &o, quitAfter: o.QuitAfter}
	return nil
}

func (p *Player) CaptureStatus() recording.Status {
	c := &p.capture
	if c.live != nil {
		return c.live.Status()
	}
	return c.status
}

func (p *Player) PauseCapture(paused bool) error {
	c := &p.capture
	if c.live == nil {
		return recording.ErrStopped
	}
	return c.live.Pause(time.Since(c.epoch), paused)
}

func (p *Player) StopCapture() error {
	c := &p.capture
	if c.live != nil {
		return c.live.Stop(time.Since(c.epoch))
	}
	if c.request != nil {
		p.CancelCapture()
	}
	return nil
}

func (p *Player) CancelCapture() {
	c := &p.capture
	if c.request != nil {
		c.request = nil
		c.complete(context.Canceled)
	}
	if c.live != nil {
		c.live.Cancel()
	}
	if c.cancel != nil {
		c.cancel()
	}
}

func (c *captureState) complete(err error) {
	if c.live != nil {
		c.status = c.live.Status()
	}
	if c.cancel != nil {
		c.cancel()
	}
	if c.status.Err == nil || err != nil {
		c.status.Err = err
	}
	c.status.Done = true
	c.live, c.still, c.cancel, c.buffer = nil, nil, nil, nil
}

func (p *Player) finishCapture() error {
	c := &p.capture
	if c.request != nil {
		c.request = nil
		c.complete(errors.New("capture: no frames presented"))
	}
	if c.live != nil {
		var err error
		if !c.live.Status().Done {
			err = p.StopCapture()
		}
		if err != nil {
			c.live.Cancel()
		}
		<-c.live.Done()
		c.complete(err)
	}
	if c.still != nil {
		c.complete(<-c.still)
	}
	if errors.Is(c.status.Err, context.Canceled) {
		return nil
	}
	return c.status.Err
}

func (c *captureState) begin(p *Player) error {
	o := *c.request
	c.request = nil
	if o.Width == 0 {
		m := p.Engine.Metrics()
		o.Width, o.Height = m.PixelW, m.PixelH
	}
	if o.Width < 1 || o.Height < 1 || o.Width > 4096 || o.Height > 4096 {
		return capture.ErrFormat
	}
	if strings.EqualFold(filepath.Ext(o.Path), ".png") {
		img := image.NewRGBA(image.Rect(0, 0, o.Width, o.Height))
		if err := c.read(p, img); err != nil {
			return err
		}
		ctx, cancel := context.WithCancel(context.Background())
		ch := make(chan error, 1)
		c.still, c.cancel, c.buffer = ch, cancel, nil
		go func() { ch <- recording.SavePNG(ctx, o.Path, img) }()
		return nil
	}
	cfg := capture.Config{Format: matroska.Format{Width: o.Width, Height: o.Height}, FPS: media.Rate{Num: uint32(o.FPS), Den: 1}, Out: media.Second * media.Tick(o.Seconds)}
	var feed recording.AudioFeed
	if o.Audio {
		cfg.Format.Rate, cfg.Format.Channels = 48000, 2
		if m, ok := engine.Service[mixout.Source](p.Engine, mixout.ID); ok {
			tap, err := m.RecordOutput(65536)
			if err != nil {
				return err
			}
			if tap != nil {
				cfg.Format.Rate, feed = tap.SampleRate(), tap
			}
		}
	}
	live, err := recording.StartFile(context.Background(), o.Path, cfg, feed, 0)
	if err != nil {
		if feed != nil {
			feed.Stop()
		}
		return err
	}
	c.epoch, c.live = time.Now(), live
	return nil
}

func (d driver) FrameFinished() {
	p := d.p
	c := &p.capture
	if c.quitAfter {
		defer func() {
			if c.status.Done {
				c.quitAfter = false
				p.Engine.Quit()
			}
		}()
	}
	if c.request != nil {
		if err := c.begin(p); err != nil {
			c.complete(err)
			return
		}
	}
	if c.still != nil {
		select {
		case err := <-c.still:
			c.complete(err)
		default:
		}
	}
	if c.live == nil {
		return
	}
	select {
	case <-c.live.Done():
		c.complete(nil)
	default:
		err := c.live.Capture(time.Since(c.epoch), func(dst *image.RGBA) error { return c.read(p, dst) })
		if err != nil && !errors.Is(err, recording.ErrStopped) {
			c.live.Cancel()
			<-c.live.Done()
			c.complete(err)
		}
	}
}

func (c *captureState) read(p *Player, dst *image.RGBA) error {
	r, ok := p.Engine.GPU().(gpu.BackbufferReader)
	if !ok {
		return errors.New("capture: backbuffer readback unavailable")
	}
	m := p.Engine.Metrics()
	w, h := m.PixelW, m.PixelH
	if w < 1 || h < 1 || w > 8192 || h > 8192 || w*h > 16<<20 {
		return capture.ErrFormat
	}
	n := w * h * 4
	if cap(c.buffer) < n {
		c.buffer = make([]byte, n)
	}
	c.buffer = c.buffer[:n]
	if err := r.ReadBackbuffer(w, h, c.buffer); err != nil {
		return err
	}
	recording.Fit(dst, c.buffer, w, h, true)
	return nil
}
