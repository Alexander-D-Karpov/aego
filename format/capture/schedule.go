// Package capture schedules images and PCM from one timeline clock.
package capture

import (
	"errors"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/matroska"
)

type Config struct {
	Format  matroska.Format
	FPS     media.Rate
	In, Out media.Tick
}

type Plan struct {
	cfg         Config
	frames      int
	first, last int64
	duration    int64
}

type Frame struct {
	Index                  int
	At                     media.Tick
	PTS                    int64
	FirstSample, EndSample int64
}

var (
	ErrRange  = errors.New("capture: select a positive range of at most 24 hours, 1–240 FPS and at most 1048576 pictures")
	ErrFormat = errors.New("capture: expected up to 4096×4096 with optional mono or stereo PCM at 8–192 kHz")
)

func NewPlan(c Config) (Plan, error) {
	f := c.Format
	if f.Width < 1 || f.Height < 1 || f.Width > 4096 || f.Height > 4096 || f.Channels < 0 || f.Channels > 2 || (f.Channels == 0 && f.Rate != 0) || (f.Channels > 0 && (f.Rate < 8000 || f.Rate > 192000)) {
		return Plan{}, ErrFormat
	}
	if c.In < 0 || c.Out <= c.In || c.Out-c.In > 86400*media.Second || c.FPS.Den == 0 || c.FPS.Num < c.FPS.Den || uint64(c.FPS.Num) > 240*uint64(c.FPS.Den) {
		return Plan{}, ErrRange
	}
	length := c.Out - c.In
	count, err := c.FPS.Nearest(length)
	if err != nil || count > 1<<20 {
		return Plan{}, ErrRange
	}
	at, err := c.FPS.At(count)
	if err != nil {
		return Plan{}, err
	}
	if at < length {
		count++
	}
	if count == 0 || count > 1<<20 {
		return Plan{}, ErrRange
	}
	ns, err := media.Rescale(int64(length), matroska.Second, int64(media.Second))
	if err != nil {
		return Plan{}, err
	}
	p := Plan{cfg: c, frames: int(count), duration: ns}
	if f.Channels > 0 {
		if p.first, err = p.sample(c.In); err != nil {
			return Plan{}, err
		}
		if p.last, err = p.sample(c.Out); err != nil {
			return Plan{}, err
		}
		if p.last <= p.first {
			return Plan{}, ErrRange
		}
	}
	return p, nil
}

func (p Plan) Frames() int       { return p.frames }
func (p Plan) DurationNS() int64 { return p.duration }
func (p Plan) Samples() int64    { return p.last - p.first }
func (p Plan) Config() Config    { return p.cfg }

func (p Plan) sample(t media.Tick) (int64, error) {
	if p.cfg.Format.Channels == 0 {
		return 0, nil
	}
	return media.Rescale(int64(t), int64(p.cfg.Format.Rate), int64(media.Second))
}

func (p Plan) Frame(index int) (Frame, error) {
	if index < 0 || index >= p.frames {
		return Frame{}, ErrRange
	}
	offset, err := p.cfg.FPS.At(int64(index))
	if err != nil {
		return Frame{}, err
	}
	f := Frame{Index: index, At: p.cfg.In + offset, EndSample: p.last}
	f.PTS, err = media.Rescale(int64(offset), matroska.Second, int64(media.Second))
	if err != nil {
		return Frame{}, err
	}
	if f.FirstSample, err = p.sample(f.At); err != nil {
		return Frame{}, err
	}
	if index+1 < p.frames {
		next, err := p.cfg.FPS.At(int64(index + 1))
		if err != nil {
			return Frame{}, err
		}
		f.EndSample, err = p.sample(p.cfg.In + next)
		if err != nil {
			return Frame{}, err
		}
	}
	return f, nil
}
