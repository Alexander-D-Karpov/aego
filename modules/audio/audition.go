//go:build !aego_runtime && !aego_try

package audio

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"

	"aego/asset"
	"aego/audio/codec"
	"aego/audio/mix"
	"aego/core/ids"
)

// PrepareAudition reads a half-open range of original sample frames on the worker.
// Only the returned function accesses the module and it must run on the editor thread.
func (m *Module) PrepareAudition(ctx context.Context, id ids.AssetID, raw []byte, start, end int64) (func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if id.IsZero() || len(raw) > maxPrivatePreviewBytes {
		return nil, errors.New("audio: invalid audition input")
	}
	a, err := asset.DecodeAudio(raw)
	if err != nil {
		return nil, err
	}
	if a.Rate < 8000 || a.Rate > 384000 || start < 0 || end <= start || end > a.Frames || end-start > int64(a.Rate)*60 || end-start > (16<<20)/4/int64(a.Channels) || math.IsNaN(float64(a.Gain)) || math.IsInf(float64(a.Gain), 0) {
		return nil, errors.New("audio: select a valid interval up to 60 seconds and 16 MiB of PCM")
	}
	d, err := codec.Open(bytes.NewReader(a.Data), "")
	if err != nil {
		return nil, err
	}
	defer d.Close()
	if info := d.Info(); info.SampleRate != a.Rate || info.Channels != a.Channels || info.Frames != a.Frames {
		return nil, errors.New("audio: audition metadata differs from the clip")
	}
	if start != 0 {
		if err = d.SeekFrame(start); err != nil {
			return nil, err
		}
	}
	pcm := make([]float32, int(end-start)*a.Channels)
	for at := 0; at < len(pcm); {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		n, e := d.Read(pcm[at:min(at+4096*a.Channels, len(pcm))])
		at += n * a.Channels
		if e != nil && !errors.Is(e, io.EOF) {
			return nil, e
		}
		if (n == 0 || e != nil) && at < len(pcm) {
			return nil, io.ErrUnexpectedEOF
		}
	}
	clip := &Clip{ID: id, Gain: a.Gain, Mem: &mix.Memory{PCM: pcm, Rate: a.Rate, Channels: a.Channels}}
	return func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if m == nil || m.mixer == nil {
			return errNoOutput
		}
		if float64(a.Rate) > mix.MaxRateRatio*float64(m.mixer.SampleRate()) {
			return errors.New("audio: audition rate exceeds mixer limit")
		}
		return m.previewClip(clip, false)
	}, nil
}
