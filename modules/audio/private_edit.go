//go:build !aego_runtime

package audio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/audio/core/codec"
	"go.akarpov.ru/aego/modules/audio/core/edit"
	"go.akarpov.ru/aego/modules/audio/core/edit/codecsource"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

// PrepareEditStream owns encoded bytes and an immutable edit. Each feeder gets its own trim-relative decoder.
func PrepareEditStream(ctx context.Context, id ids.AssetID, src []byte, doc audioedit.Document, rate int, gain float32, loopStart, loopEnd int64) (*PreparedPreview, error) {
	if ctx == nil || id.IsZero() || len(src) == 0 || len(src) > MaxPrivatePreviewPayloadBytes || rate < 8000 || rate > 384000 || math.IsNaN(float64(gain)) || math.IsInf(float64(gain), 0) {
		return nil, errors.New("audio: invalid stream parameters")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := doc.Validate(); err != nil {
		return nil, err
	}
	doc = doc.Clone()
	s := doc.Source
	frames := doc.Trim.Length()
	if s.AssetID != id.String() || s.Channels > 2 || s.SampleRate < 8000 || s.SampleRate > 384000 || float64(s.SampleRate) > mix.MaxRateRatio*float64(rate) ||
		(loopStart != 0 || loopEnd != 0) && (loopStart < 0 || loopStart >= loopEnd || loopEnd > frames) ||
		frames > 64000000/int64(max(1, len(doc.Operations))) {
		return nil, errors.New("audio: invalid edit stream layout or work budget")
	}
	owned := bytes.Clone(src)
	if fmt.Sprintf("%x", sha256.Sum256(owned)) != s.SHA256 {
		return nil, ErrPreviewSeekSourceChanged
	}
	format := asset.AudioWAV
	switch {
	case s.Codec == "ogg" && bytes.HasPrefix(owned, []byte("OggS")):
		format = asset.AudioOgg
	case s.Codec == "wav" && len(owned) >= 12 && string(owned[:4]) == "RIFF" && string(owned[8:12]) == "WAVE":
	default:
		return nil, ErrPreviewSeekSourceChanged
	}
	open := func(body []byte) (codec.Decoder, error) {
		d, err := codec.Open(bytes.NewReader(body), s.Path)
		if err != nil {
			return nil, err
		}
		// The preparation context ends before playback. The feeder owns cancellation between bounded reads.
		edit, err := codecsource.NewEditedDecoder(context.Background(), d, doc)
		if err != nil {
			_ = d.Close()
			return nil, err
		}
		return edit, nil
	}
	d, err := open(owned)
	if err != nil {
		return nil, err
	}
	if err = d.Close(); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	art := &asset.AudioArtifact{Format: format, Rate: s.SampleRate, Channels: s.Channels, Frames: frames, LoopStart: loopStart, LoopEnd: loopEnd, Gain: gain, Bus: "ui", Stream: true, Data: owned}
	clip := &Clip{ID: id, Art: art, Bus: int(BusUI), Gain: gain, Seconds: float32(frames) / float32(s.SampleRate), decoder: open}
	return &PreparedPreview{clip: clip, rate: rate}, nil
}
