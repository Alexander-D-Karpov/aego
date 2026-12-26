package audio

import (
	"bytes"
	"context"
	"errors"
	"math"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/audio/core/codec"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

// MaxPrivatePreviewPayloadBytes bounds the private WAV/OGG payload before its AEAU header.
const MaxPrivatePreviewPayloadBytes = 64 << 20

const maxPrivatePreviewBytes = MaxPrivatePreviewPayloadBytes + 512

// PreparedPreview owns a private decoded generation and mixer rate outside the shared asset cache.
type PreparedPreview struct {
	clip *Clip
	rate int
}

// PreviewArtifact plays a private WAV/OGG snapshot on the owner thread; keep raw immutable and guard generation, disk and cancellation before playback.
func (m *Module) PreviewArtifact(id ids.AssetID, raw []byte, loop bool) error {
	if id.IsZero() {
		return errNoClip
	}
	if m == nil || m.mixer == nil {
		return errNoOutput
	}
	prepared, err := PreparePreviewArtifact(context.Background(), id, raw, m.mixer.SampleRate())
	if err != nil {
		return err
	}
	return m.PreviewPrepared(prepared, loop)
}

// PreparePreviewArtifact copies and decodes without Module, mixer or cache; keep raw immutable, recheck generations and expect cooperative cancellation.
func PreparePreviewArtifact(ctx context.Context, id ids.AssetID, raw []byte, rate int) (*PreparedPreview, error) {
	if ctx == nil {
		return nil, errors.New("audio: private preview needs a context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if id.IsZero() {
		return nil, errNoClip
	}
	if rate < 8000 || rate > 384000 {
		return nil, errors.New("audio: invalid preview output sample rate")
	}
	if len(raw) > maxPrivatePreviewBytes {
		return nil, errors.New("audio: private preview artifact exceeds its size budget")
	}
	owned := bytes.Clone(raw)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a, err := asset.DecodeAudio(owned)
	if err != nil {
		return nil, err
	}
	validFormat := a.Format == asset.AudioWAV && wav.Match(a.Data) ||
		a.Format == asset.AudioOgg && len(a.Data) >= 4 && string(a.Data[:4]) == "OggS"
	if !validFormat || a.Rate < 8000 || a.Rate > 384000 || a.Frames <= 0 ||
		math.IsNaN(float64(a.Gain)) || math.IsInf(float64(a.Gain), 0) ||
		(a.LoopStart != 0 || a.LoopEnd != 0) && (a.LoopStart < 0 || a.LoopEnd <= a.LoopStart || a.LoopEnd > a.Frames) {
		return nil, errors.New("audio: invalid private preview artifact")
	}
	d, err := codec.Open(bytes.NewReader(a.Data), "")
	if err != nil {
		return nil, err
	}
	info := d.Info()
	closeErr := d.Close()
	if closeErr != nil {
		return nil, closeErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if info.SampleRate != a.Rate || info.Channels != a.Channels || info.Frames != a.Frames {
		return nil, errors.New("audio: private preview layout does not match its payload")
	}
	if a.Stream && float64(a.Rate) > mix.MaxRateRatio*float64(rate) {
		return nil, errors.New("audio: private preview sample rate exceeds the mixer limit")
	}
	if !a.Stream {
		maxFrames := int64(codec.MaxMemory/4) / int64(a.Channels)
		if a.Frames > maxFrames || a.Frames > maxFrames*int64(a.Rate)/int64(rate) {
			return nil, errors.New("audio: resampled private preview exceeds the memory budget")
		}
	}
	c, err := decodeClip(id, owned, rate)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.Mem != nil && c.Mem.Frames() != a.Frames*int64(rate)/int64(a.Rate) {
		return nil, errors.New("audio: private preview payload ended before its declared length")
	}
	return &PreparedPreview{clip: c, rate: rate}, nil
}

// PreviewPrepared queues a private clip on the owner thread, rejecting stale output rates before stopping existing voices.
func (m *Module) PreviewPrepared(prepared *PreparedPreview, loop bool) error {
	if m == nil || m.mixer == nil {
		return errNoOutput
	}
	if prepared == nil || prepared.clip == nil || prepared.rate != m.mixer.SampleRate() {
		return errors.New("audio: private preview is missing or uses a different output sample rate")
	}
	return m.previewClip(prepared.clip, loop)
}
