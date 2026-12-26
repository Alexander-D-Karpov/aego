//go:build !aego_runtime && !aego_try

package audio

import (
	"context"
	"errors"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

func TestAuditionReadsOnlyRequestedFrames(t *testing.T) {
	mx, err := mix.New(mix.Config{SampleRate: 48000, Channels: 2, Buses: BusDescs()})
	if err != nil {
		t.Fatal(err)
	}
	m := &Module{mixer: mx}
	id := ids.NewAssetID()
	pcm := make([]float32, 9600*2)
	for i := range pcm {
		if i < 3200 || i >= 6400 {
			pcm[i] = 0.5
		}
	}
	art := &asset.AudioArtifact{Format: asset.AudioWAV, Rate: 48000, Channels: 2, Frames: 9600, Gain: 1, Stream: true, Loop: true, Data: wav.Encode(pcm, 48000, 2, wav.EncodeOptions{Float: true})}
	raw := asset.EncodeAudio(art)
	play, err := m.PrepareAudition(t.Context(), id, raw, 1600, 3200)
	if err != nil {
		t.Fatal(err)
	}
	if !m.PreviewClip().IsZero() {
		t.Fatal("worker published playback")
	}
	if err = play(); err != nil {
		t.Fatal(err)
	}
	if frames, rate, ok := m.PreviewMemorySeekRange(); !ok || rate != 48000 || frames != 1600 {
		t.Fatal(frames, rate, ok)
	}
	for _, r := range [][2]int64{{-1, 0}, {0, 0}, {1, 9601}, {7, 5}} {
		if _, err = m.PrepareAudition(t.Context(), id, raw, r[0], r[1]); err == nil {
			t.Fatal(r)
		}
	}
	out := make([]float32, 4096)
	mx.Mix(out)
	for _, value := range out {
		if value != 0 {
			t.Fatal("leaked samples past trim", value)
		}
	}
	if mx.Live(m.preview) {
		t.Fatal("selection looped")
	}
	ctx, cancel := context.WithCancel(t.Context())
	play, err = m.PrepareAudition(ctx, id, raw, 0, 1600)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if !errors.Is(play(), context.Canceled) {
		t.Fatal("cancelled range published")
	}
	play, err = m.PrepareAudition(t.Context(), id, raw, 0, 1600)
	if err != nil {
		t.Fatal(err)
	}
	if err = play(); err != nil {
		t.Fatal(err)
	}
	mx.Mix(out)
	if out[1800] == 0 || out[4095] != 0 {
		t.Fatal("truncated or extended range")
	}
}
