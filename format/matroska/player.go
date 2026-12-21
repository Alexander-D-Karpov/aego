package matroska

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"time"
)

// Source captures a specific revision of a clip and must permit reads off the owner thread.
type Source interface {
	Poster(context.Context) ([]byte, error)
	Open(context.Context) (*Clip, io.Closer, error)
}

type Phase string

const (
	Preparing Phase = "preparing"
	Ready     Phase = "ready"
	Playing   Phase = "playing"
	Buffering Phase = "buffering"
	Paused    Phase = "paused"
	Seeking   Phase = "seeking"
	Ended     Phase = "ended"
	Stopped   Phase = "stopped"
	Failed    Phase = "failed"
	Released  Phase = "released"
)

type Picture struct {
	Pixels *image.RGBA
	Index  int
	PTS    int64
}

type Playback struct {
	Phase    Phase
	Position int64
	Duration int64
	Skipped  int64
	Err      error
}

type PlaybackProfile struct {
	Playback
	Bytes, ImageBytes int64
	DecodeTime        time.Duration
	InFlight, Ready   int
}

type decoded struct {
	duration time.Duration
	clip     *Clip
	frame    Picture
	err      error
}

// Player is driven from one owner thread. Only the worker reads the movie and publishes immutable pictures.
type Player struct {
	sourceBytes int64
	decodeTime  time.Duration
	state       Playback
	clip        *Clip
	picture     Picture
	poster      *image.RGBA
	mode        Phase
	cancel      context.CancelFunc
	requests    chan int
	results     chan decoded
	waiting     int
	deadline    time.Time
	timeout     time.Duration
	seek        bool
}

func (p *Player) Profile() PlaybackProfile {
	v := PlaybackProfile{Playback: p.state, Bytes: p.sourceBytes, DecodeTime: p.decodeTime, Ready: len(p.results)}
	if p.waiting >= 0 && p.cancel != nil {
		v.InFlight = 1
	}
	if p.picture.Pixels != nil {
		v.ImageBytes = int64(len(p.picture.Pixels.Pix))
	}
	if p.poster != nil && p.poster != p.picture.Pixels {
		v.ImageBytes += int64(len(p.poster.Pix))
	}
	return v
}

// Mode is the requested playback state while Phase may still be preparing, seeking or buffering.
func (p *Player) Mode() Phase      { return p.mode }
func (p *Player) Status() Playback { return p.state }
func (p *Player) Picture() Picture { return p.picture }
func (p *Player) Clip() *Clip      { return p.clip }

func (p *Player) Prepare(ctx context.Context, source Source, timeout time.Duration) error {
	if source == nil || ctx == nil || timeout <= 0 {
		return errors.New("video: missing source, lifetime or load timeout")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	p.Close()
	ctx, cancel := context.WithCancel(ctx)
	*p = Player{state: Playback{Phase: Preparing}, mode: Ready, cancel: cancel, waiting: -1,
		picture: Picture{Index: -1}, requests: make(chan int, 1), results: make(chan decoded, 1),
		timeout: timeout, deadline: time.Now().Add(timeout)}
	if sized, ok := source.(interface{ Size() int64 }); ok {
		p.sourceBytes = sized.Size()
	}
	go decodePictures(ctx, source, p.requests, p.results)
	return nil
}

func (p *Player) finish(phase Phase, err error) {
	if p.cancel != nil {
		p.cancel()
	}
	// A failed decode may still show the authored poster, never a stale playback frame.
	fallback := Picture{Index: -1}
	if phase == Failed {
		fallback.Pixels = p.poster
	}
	*p = Player{state: Playback{Phase: phase, Err: err}, picture: fallback, waiting: -1}
}
func (p *Player) Stop()  { p.finish(Stopped, nil) }
func (p *Player) Close() { p.finish(Released, nil) }

// SeekNS sets a clip-relative position in nanoseconds. The previous picture is withdrawn immediately.
func (p *Player) SeekNS(ns int64) bool {
	if p.clip == nil || ns < 0 || ns >= p.state.Duration {
		return false
	}
	p.state.Position = ns
	if p.mode == Ended {
		p.mode = Paused
	}
	p.seek = true
	p.picture = Picture{Index: -1}
	p.request()
	return true
}

func (p *Player) Play() bool {
	if p.cancel == nil {
		return false
	}
	if p.mode == Ended {
		p.SeekNS(0)
	}
	p.mode = Playing
	p.request()
	return true
}
func (p *Player) Pause() bool {
	if p.cancel == nil || p.mode == Ended {
		return false
	}
	p.mode = Paused
	p.request()
	return true
}

// Advance follows the caller's clock, skipping late images without iterating intervening frames.
func (p *Player) Advance(delta int64) {
	if p.mode != Playing || p.clip == nil || delta <= 0 {
		return
	}
	left := p.state.Duration - p.state.Position
	if delta >= left {
		if !p.clip.Loop {
			p.mode = Ended
			p.state.Position = p.state.Duration
		} else {
			p.state.Position = (delta - left) % p.state.Duration
			p.seek = true
			p.picture = Picture{Index: -1}
		}
	} else {
		p.state.Position += delta
	}
	p.request()
}

func (p *Player) target() int {
	return p.clip.FrameAt(p.clip.In + min(p.state.Position, p.state.Duration-1))
}

func (p *Player) request() {
	if p.clip == nil {
		return
	}
	index := p.target()
	if p.picture.Index == index {
		p.seek = false
		p.state.Phase = p.mode
		return
	}
	if p.seek {
		p.state.Phase = Seeking
	} else {
		p.state.Phase = Buffering
	}
	if p.waiting >= 0 {
		return
	}
	p.deadline = time.Now().Add(p.timeout)
	p.requests <- index
	p.waiting = index
}

// Poll publishes at most one result per call. It never waits for disk or decoding.
func (p *Player) Poll() Playback {
	if p.cancel == nil {
		return p.state
	}
	select {
	case result, ok := <-p.results:
		switch {
		case !ok:
			p.finish(Failed, context.Canceled)
		case result.err != nil:
			p.finish(Failed, result.err)
		case result.clip != nil:
			p.clip = result.clip
			p.state.Duration = p.clip.Out - p.clip.In
			p.request()
		case result.frame.Index < 0:
			p.poster = result.frame.Pixels
			p.picture = result.frame
		default:
			p.waiting = -1
			p.decodeTime = result.duration
			i := result.frame.Index
			// Continuous playback can present a late picture until its replacement arrives.
			if i == p.target() || !p.seek && i < p.target() {
				if prev := p.picture.Index; prev >= 0 && i > prev {
					p.state.Skipped += int64(i - prev - 1)
				}
				p.picture = result.frame
			}
			p.request()
		}
	default:
		if (p.clip == nil || p.waiting >= 0) && time.Now().After(p.deadline) {
			p.finish(Failed, context.DeadlineExceeded)
		}
	}
	return p.state
}

func rgba(img image.Image) *image.RGBA {
	r := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(dst, dst.Bounds(), img, r.Min, draw.Src)
	return dst
}

func decodePictures(ctx context.Context, src Source, requests <-chan int, out chan<- decoded) {
	defer close(out)
	send := func(r decoded) bool {
		select {
		case <-ctx.Done():
			return false
		case out <- r:
			return true
		}
	}
	raw, err := src.Poster(ctx)
	if err == nil {
		config, e := jpeg.DecodeConfig(bytes.NewReader(raw))
		if e != nil || config.Width < 1 || config.Height < 1 || config.Width > 320 || config.Height > 320 {
			err = errFormat
		}
	}
	if err != nil {
		send(decoded{err: err})
		return
	}
	poster, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		send(decoded{err: err})
		return
	}
	if !send(decoded{frame: Picture{Pixels: rgba(poster), Index: -1}}) || ctx.Err() != nil {
		return
	}
	clip, closer, err := src.Open(ctx)
	if closer != nil {
		defer closer.Close()
	}
	if err == nil {
		err = clip.Validate()
	}
	if err != nil {
		send(decoded{err: err})
		return
	}
	if !send(decoded{clip: clip}) {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case i := <-requests:
			if ctx.Err() != nil {
				return
			}
			start := time.Now()
			img, err := clip.Decode(i)
			if err != nil {
				send(decoded{err: err})
				return
			}
			if !send(decoded{frame: Picture{Pixels: rgba(img), Index: i, PTS: clip.PTS(i)}, duration: time.Since(start)}) {
				return
			}
		}
	}
}
