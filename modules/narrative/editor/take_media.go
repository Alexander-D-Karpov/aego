package editor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/audio/core/codec"
	_ "go.akarpov.ru/aego/modules/audio/core/codec/vorbis"
	_ "go.akarpov.ru/aego/modules/audio/core/codec/wav"
	"go.akarpov.ru/aego/modules/audio/core/dsp"
)

type takeResolver interface {
	sequence.Source
	asset.AudioSource
	asset.VideoResolver
}

// Only the owner resolves assets. Readers and decoded buffers belong to the encoder worker.
type takeMedia struct {
	program *sequence.Program
	sources map[ids.AssetID]*takeStream
	samples []sequence.Sample
}

type takeStream struct {
	artifact          *asset.AudioArtifact
	source            asset.VideoSource
	movie             *matroska.Clip
	decoder           codec.Decoder
	file              io.Closer
	rate, channels    int
	total, first, end int64
	gain              float32
	pcm               []float32
	raw               []int16
	picture           *image.RGBA
	index             int
}

const (
	takeMediaLimit = 32
	takeAudioBlock = 2048
)

func bindMedia(p *sequence.Program, id ids.AssetID, src takeResolver, localized func(ids.AssetID) ids.AssetID, sound bool) (*takeMedia, error) {
	m := &takeMedia{program: p, sources: make(map[ids.AssetID]*takeStream)}
	budget := 128 << 20
	err := p.CheckAssets(id, src, func(kind string, key ids.AssetID) error {
		switch kind {
		case "video":
		case "sound", "voice", "music":
			if !sound {
				return nil
			}
		default:
			return nil
		}
		if _, ok := m.sources[key]; ok {
			return nil
		}
		if src == nil || len(m.sources) >= takeMediaLimit {
			return errors.New("sequence: too many media sources or missing resolver")
		}
		target := key
		if localized != nil {
			target = localized(key)
		}
		s := &takeStream{gain: 1, index: -1}
		if kind == "video" {
			source, err := src.Video(target)
			if err != nil {
				return err
			}
			if source == nil {
				return fmt.Errorf("sequence: missing movie %s", target)
			}
			s.source = source
		} else {
			data, ok := src.Audio(target)
			if !ok {
				return fmt.Errorf("sequence: missing sound %s", target)
			}
			if len(data) > budget {
				return codec.ErrTooLarge
			}
			budget -= len(data)
			info, err := asset.DecodeAudio(data)
			if err != nil {
				return err
			}
			if !(info.Gain >= 0 && info.Gain <= math.MaxFloat32) {
				return errors.New("sequence: non-finite or negative audio gain")
			}
			s.artifact = info
		}
		m.sources[key] = s
		return nil
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (m *takeMedia) close() error {
	var err error
	for _, s := range m.sources {
		if s.file != nil {
			err = errors.Join(err, s.file.Close())
			s.file = nil
		}
		s.picture, s.decoder, s.movie = nil, nil, nil
	}
	return err
}

func (s *takeStream) open(ctx context.Context) error {
	if s.movie != nil || s.decoder != nil {
		return nil
	}
	if s.source != nil {
		c, file, err := s.source.Open(ctx)
		s.file = file
		if err != nil {
			return err
		}
		if err = c.Validate(); err != nil {
			return err
		}
		s.movie = c
		f := c.Format()
		s.rate, s.channels, s.total = f.Rate, f.Channels, c.Samples()
	} else {
		d, err := codec.Open(bytes.NewReader(s.artifact.Data), "")
		if err != nil {
			return err
		}
		s.file = d
		i := d.Info()
		if i.SampleRate != s.artifact.Rate || i.Channels != s.artifact.Channels || i.Frames < 0 || i.SampleRate < 1 || i.SampleRate > 384000 {
			return codec.ErrLayout
		}
		s.decoder, s.rate, s.channels, s.total, s.gain = d, i.SampleRate, i.Channels, i.Frames, s.artifact.Gain
	}
	return nil
}

func (s *takeStream) moviePosition(at media.Tick) (int64, error) {
	ns, err := media.Rescale(int64(at), matroska.Second, int64(media.Second))
	if err != nil {
		return 0, err
	}
	duration := s.movie.Out - s.movie.In
	if s.movie.Loop {
		ns %= duration
	}
	if ns >= duration {
		return -1, nil
	}
	return s.movie.In + ns, nil
}

func (m *takeMedia) picture(ctx context.Context, v sequence.Sample) (*image.RGBA, error) {
	s := m.sources[v.Asset]
	if s == nil || s.source == nil {
		return nil, fmt.Errorf("sequence: missing movie for %s", v.Clip)
	}
	if err := s.open(ctx); err != nil {
		return nil, err
	}
	ns, err := s.moviePosition(v.Source)
	if err != nil {
		return nil, err
	}
	if ns < 0 {
		ns = s.movie.Out - 1
	}
	i := s.movie.FrameAt(ns)
	if s.picture == nil || i != s.index {
		img, err := s.movie.Decode(i)
		if err != nil {
			return nil, err
		}
		pixels := image.NewRGBA(img.Bounds())
		draw.Draw(pixels, pixels.Rect, img, img.Bounds().Min, draw.Src)
		s.picture, s.index = pixels, i
	}
	return s.picture, nil
}

// block uses an absolute source index so a trim, loop or reverse seek does not accumulate a resampling error.
func (s *takeStream) block(index int64) error {
	if s.pcm == nil {
		s.pcm = make([]float32, takeAudioBlock*s.channels)
	}
	count := min(int64(takeAudioBlock), s.total-index)
	dst := s.pcm[:count*int64(s.channels)]
	if s.decoder != nil {
		if s.end != index {
			if err := s.decoder.SeekFrame(index); err != nil {
				return err
			}
		}
		for len(dst) > 0 {
			n, err := s.decoder.Read(dst)
			dst = dst[n*s.channels:]
			if len(dst) == 0 {
				break
			}
			if err != nil {
				return err
			}
			if n == 0 {
				return io.ErrNoProgress
			}
		}
	} else {
		if s.raw == nil {
			s.raw = make([]int16, len(s.pcm))
		}
		n, err := s.movie.ReadPCM(s.raw[:len(dst)], index)
		if err != nil {
			return err
		}
		if int64(n) != count {
			return io.ErrUnexpectedEOF
		}
		for i := range dst {
			dst[i] = float32(s.raw[i]) / 32768
		}
	}
	s.first, s.end = index, index+count
	return nil
}

func (s *takeStream) sample(at media.Tick) (float32, float32, error) {
	if s.channels == 0 {
		return 0, 0, nil
	}
	var index int64
	var err error
	if s.movie != nil {
		ns, e := s.moviePosition(at)
		if e != nil || ns < 0 {
			return 0, 0, e
		}
		index, err = media.Rescale(ns, int64(s.rate), matroska.Second)
	} else {
		index, err = media.Rescale(int64(at), int64(s.rate), int64(media.Second))
	}
	if err != nil || index >= s.total {
		return 0, 0, err
	}
	if index < s.first || index >= s.end {
		if err := s.block(index); err != nil {
			return 0, 0, err
		}
	}
	i := int(index-s.first) * s.channels
	return s.pcm[i] * s.gain, s.pcm[i+s.channels-1] * s.gain, nil
}

func takePCM(value float32) int16 {
	if math.IsNaN(float64(value)) {
		return 0
	}
	return int16(min(32767, max(-32768, math.Round(float64(value)*32768))))
}

// mix samples the score on the audio clock, including cuts that fall between picture timestamps.
func (m *takeMedia) mix(ctx context.Context, rate int, first int64, pcm []int16) error {
	if len(pcm)%2 != 0 || rate < 1 || first < 0 {
		return codec.ErrLayout
	}
	clock := media.Rate{Num: uint32(rate), Den: 1}
	for i := 0; i < len(pcm); i += 2 {
		if i%512 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		at, err := clock.At(first + int64(i/2))
		if err != nil {
			return err
		}
		m.samples = m.program.Evaluate(m.samples, at)
		var l, r float32
		for _, v := range m.samples {
			switch v.Kind {
			case "sound", "music", "voice", "video":
			default:
				continue
			}
			if v.MuteVideo {
				continue
			}
			s := m.sources[v.Asset]
			if s == nil {
				return fmt.Errorf("sequence: no media for %s", v.Clip)
			}
			if err := s.open(ctx); err != nil {
				return err
			}
			x, y, err := s.sample(v.Source)
			if err != nil {
				return err
			}
			level := v.Weight
			if v.Kind != "video" {
				level *= v.Value
				gl, gr := dsp.Pan(2, v.Mix.Pan)
				x, y = x*gl, y*gr
			}
			l += x * level
			r += y * level
		}
		pcm[i], pcm[i+1] = takePCM(l), takePCM(r)
	}
	return nil
}
