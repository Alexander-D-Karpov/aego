package audio

import (
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/localization"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/scene"
)

type noRemap struct{}

func (noRemap) Media(ids.AssetID) ids.AssetID { return ids.AssetID{} }

func TestResolvedVoiceAndQueueRetry(t *testing.T) {
	mx, err := mix.New(mix.Config{SampleRate: 48000, Channels: 2, Buses: BusDescs()})
	if err != nil {
		t.Fatal(err)
	}
	clip := ids.NewAssetID()
	pcm := make([]float32, 48000)
	for i := range pcm {
		pcm[i] = .25
	}
	src := &previewLifecycleResolver{id: clip, raw: asset.EncodeAudio(&asset.AudioArtifact{
		Format: asset.AudioWAV, Rate: 48000, Channels: 1, Frames: 48000, Gain: 1, Data: wav.Encode(pcm, 48000, 1, wav.EncodeOptions{Float: true}),
	})}
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), src, scene.Options{})
	w := engine.NewWorld("test")
	w.SetView(localization.ServiceID, noRemap{})
	s := NewService(&Module{mixer: mx}, sc, w)
	defer s.close()
	if s.Play(clip, Options{}, scene.NodeHandle{}) != 0 {
		t.Fatal("ordinary media remapping bypassed")
	}
	first := s.StartVoice(clip)
	if first == 0 || s.recs[0].bus != BusVoice || !s.recs[0].game {
		t.Fatal(first)
	}
	out := make([]float32, 2048)
	mx.Mix(out)
	if !s.VoicePlaying(first) || out[len(out)-1] == 0 {
		t.Fatal("no mixer output")
	}
	q := mx.Commands()
	for i := 0; q.Push(mix.Command{Kind: mix.CmdBusMute, Bus: -1}); i++ {
		if i > 4096 {
			t.Fatal("unbounded queue")
		}
	}
	s.StopVoice(first)
	if s.VoicePlaying(first) || s.StartVoice(clip) != 0 || !s.recs[0].stopPending {
		t.Fatal("restarted over rejected stop")
	}
	mx.Mix(out)
	second := s.StartVoice(clip)
	if second == 0 || second == first || s.recs[0].stopPending {
		t.Fatal("no retry", second)
	}
	mx.Mix(out)
	if mx.Live(Sound(first).voice()) || !mx.Live(Sound(second).voice()) {
		t.Fatal("overlapping voices")
	}
	s.StopVoice(second)
	mx.Mix(out)
	if mx.Live(Sound(second).voice()) || out[len(out)-1] != 0 {
		t.Fatal("voice leaked")
	}
}
