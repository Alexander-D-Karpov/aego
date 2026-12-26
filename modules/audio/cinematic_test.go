package audio

import (
	"math"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/scene"
)

func TestCinematicVoiceOnWorldMixer(t *testing.T) {
	t.Run("memory", func(t *testing.T) { exerciseCue(t, false) })
	t.Run("stream", func(t *testing.T) { exerciseCue(t, true) })
}

func exerciseCue(t *testing.T, stream bool) {
	const rate = 48000
	mx, err := mix.New(mix.Config{SampleRate: rate, Channels: 2, Buses: BusDescs()})
	if err != nil {
		t.Fatal(err)
	}
	pcm := make([]float32, rate)
	for i := range pcm {
		pcm[i] = .5
		if i < rate/2 {
			pcm[i] = -.5
		}
	}
	id := ids.NewAssetID()
	src := &previewLifecycleResolver{id: id, raw: asset.EncodeAudio(&asset.AudioArtifact{Stream: stream, Loop: true, Format: asset.AudioWAV, Rate: rate, Channels: 1, Frames: rate, Gain: 1, Data: wav.Encode(pcm, rate, 1, wav.EncodeOptions{Float: true})})}
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), src, scene.Options{})
	s := NewService(&Module{mixer: mx}, sc, engine.NewWorld("cinematic"))
	defer s.close()
	c := cinematic.SoundCue{Kind: "voice", Asset: id, Source: media.Second / 2, Gain: .5, Pan: -1, Speed: 2}
	h := s.StartCue(c)
	if h == 0 || len(s.recs) != 1 || s.recs[0].bus != BusVoice {
		t.Fatal(h)
	}
	out := make([]float32, 960)
	mx.Mix(out)
	for deadline := time.Now().Add(2 * time.Second); stream && out[0] == 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
		mx.Mix(out)
	}
	if out[0] < .2 || out[1] != 0 {
		t.Fatal("wrong sample, level or pan", out[:4])
	}
	if at, ok := s.SyncCue(h, .25, 1); !ok || math.Abs(at-.52) > .0001 {
		t.Fatal("retime", at, ok)
	}
	mx.Mix(out)
	if out[len(out)-2] < .1 || out[len(out)-2] > .13 || out[len(out)-1] != 0 {
		t.Fatal("gain", out[len(out)-2:])
	}
	if at, ok := s.SyncCue(h, .25, 1); !ok || math.Abs(at-.53) > .0001 {
		t.Fatal("speed", at, ok)
	}
	s.StopCue(h)
	mx.Mix(out)
	if mx.Live(Sound(h).voice()) || out[len(out)-2] != 0 {
		t.Fatal("voice leaked")
	}
	c.Kind, c.Bus = "music", "ambience"
	h = s.StartCue(c)
	if h == 0 || s.recs[len(s.recs)-1].bus != BusAmbience || s.CurrentMusic() != 0 {
		t.Fatal("timeline replaced music", h)
	}
	s.StopCue(h)
	c.Bus = "missing"
	if s.StartCue(c) != 0 {
		t.Fatal("unknown route")
	}
	c.Bus, c.Source = "", media.Second
	if s.StartCue(c) != 0 {
		t.Fatal("past complete clip")
	}
}
