package audio

import (
	"io"
	"testing"
	"time"

	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

type videoPulse struct{}

func (videoPulse) ReadPCM(dst []int16, start int64) (int, error) {
	for i := range dst {
		if start+int64(i) < 500 {
			dst[i] = -32768
		} else {
			dst[i] = 16384
		}
	}
	return len(dst), nil
}

func TestVideoSoundWindowAndVoiceBus(t *testing.T) {
	mx, err := mix.New(mix.Config{SampleRate: 48000, Channels: 2, Buses: BusDescs()})
	if err != nil {
		t.Fatal(err)
	}
	s := NewService(&Module{mixer: mx}, nil, engine.NewWorld("test"))
	defer s.close()
	track := cinematic.AudioTrack{Reader: videoPulse{}, Start: 500, End: 24500, Channels: 1, Rate: 48000, Gain: .6}
	d := movieDecoder{track: track}
	if err := d.SeekFrame(23999); err != nil {
		t.Fatal(err)
	}
	var samples [5]float32
	if n, err := d.Read(samples[:]); n != 1 || err != nil || samples[0] != .5 {
		t.Fatal(n, err, samples)
	}
	if _, err := d.Read(samples[:]); err != io.EOF {
		t.Fatal("outside trim", err)
	}
	if err := d.SeekFrame(-1); err == nil {
		t.Fatal("negative seek")
	}
	id := s.PlayVideoSound(track)
	if id == 0 || s.recs[0].bus != BusVoice {
		t.Fatal(id)
	}
	out := make([]float32, 1024)
	end := time.Now().Add(2 * time.Second)
	for {
		mx.Mix(out)
		if out[len(out)-1] > 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("no signal", out[len(out)-1])
		}
		time.Sleep(time.Millisecond)
	}
	v := out[len(out)-1]
	if at, ok := s.VideoSoundPosition(id); !ok || at <= 0 || at > .5 {
		t.Fatal("position", at, ok)
	}
	s.VideoSoundGain(id, .15)
	mx.Mix(out)
	if a := out[len(out)-1]; a < .24*v || a > .26*v {
		t.Fatal("gain", v, a)
	}
	mx.SetBusMute(int(BusVoice), true)
	mx.Mix(out)
	if a := out[len(out)-1]; a != 0 {
		t.Fatal("voice mute", a)
	}
	s.StopVideoSound(id)
	mx.Mix(out)
	if _, ok := s.VideoSoundPosition(id); ok || mx.Live(Sound(id).voice()) {
		t.Fatal("stale voice")
	}
}
