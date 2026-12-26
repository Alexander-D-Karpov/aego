package story

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	a "go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/audio/core/codec"
	"go.akarpov.ru/aego/modules/audio/core/codec/wav"
	"go.akarpov.ru/aego/modules/audio/core/dsp"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

type scoreFiles struct {
	asset.Resolver
	clips map[ids.AssetID][]byte
	id    ids.AssetID
	data  []byte
}

func (f *scoreFiles) Audio(id ids.AssetID) ([]byte, bool) { b, ok := f.clips[id]; return b, ok }
func (f *scoreFiles) Data(id ids.AssetID) ([]byte, bool)  { return f.data, id == f.id }
func (f *scoreFiles) Table(ids.AssetID) ([]byte, bool)    { return nil, false }
func (s *source) assetID(path string) (ids.AssetID, error) {
	meta, err := a.Parse(s.files[path+".meta"], path+".meta")
	if err != nil {
		return ids.AssetID{}, err
	}
	id, _ := meta.Field("id")
	return ids.ParseAssetID(id.Str)
}
func (s *source) instruments() (*scoreFiles, error) {
	id, err := s.assetID(scorePath)
	if err != nil {
		return nil, err
	}
	f := &scoreFiles{id: id, clips: map[ids.AssetID][]byte{}, data: s.files[scorePath]}
	for _, name := range []string{"dusk", "beacon", "pressure", "daybreak"} {
		path := "assets/music/" + name + ".wav"
		clip, err := s.assetID(path)
		if err != nil {
			return nil, err
		}
		raw := s.files[path]
		d, err := wav.Open(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		info := d.Info()
		d.Close()
		f.clips[clip] = asset.EncodeAudio(&asset.AudioArtifact{Format: asset.AudioWAV, Rate: info.SampleRate, Channels: info.Channels, Frames: info.Frames, Gain: 1, Data: raw})
	}
	return f, nil
}

type audition struct {
	host        *audio.Module
	preview     audio.ScorePreview
	last        settings
	voice       mix.VoiceID
	snapshot    audio.SnapshotHandle
	transition  uint64
	zone        string
	attenuation float32
}

func (s *source) audition(c settings) (*audition, error) {
	routes := audio.BusDescs()
	if c.Lesson == "mix" {
		room, _ := dsp.RoomPreset("tunnel")
		routes = append(routes, mix.BusDesc{ID: "radio", Parent: "sfx", Sends: []mix.Send{{To: "echo", Room: room, Gain: float32(c.Send) / 100}}}, mix.BusDesc{ID: "echo", Parent: "ambience"})
	}
	m, err := audio.NewOfflinePreview(mix.Config{SampleRate: sampleRate, Channels: 2, Voices: 16, Buses: routes, Block: 512})
	if err != nil {
		return nil, err
	}
	x := &audition{host: m}
	if c.Lesson == "music" {
		f, err := s.instruments()
		if err != nil {
			return nil, err
		}
		types, score, err := audio.LoadPreviewScore(f, f.id)
		if err != nil {
			return nil, err
		}
		for i := range score.Transitions {
			if score.Transitions[i].From == "watch" {
				when := "now"
				if c.Bar {
					when = "bar"
				}
				score.Transitions[i].Boundary = when
			}
		}
		x.preview, err = m.PreviewScore(types, f, f.id, score, "watch")
		if err != nil {
			return nil, err
		}
		x.last = c
		x.last.Section = "watch"
		x.last.Stem = false
	} else {
		d, err := wav.Open(bytes.NewReader(s.files["assets/voice/power."+c.Language+".radio.wav"]))
		if err != nil {
			return nil, err
		}
		defer d.Close()
		mem, err := codec.DecodeAll(d, sampleRate)
		if err != nil {
			return nil, err
		}
		radio, _ := m.Mixer().Bus("radio")
		x.voice = m.Mixer().Play(mix.PlayParams{Bus: radio, Memory: mem, Gain: 1, Pitch: 1, Loop: true})
		if !x.voice.Valid() {
			return nil, errors.New("radio playback rejected")
		}
	}
	return x, nil
}
func (x *audition) controls(c settings) error {
	if x.last == c {
		return nil
	}
	if c.Lesson == "music" {
		if c.Stem != x.last.Stem && !x.preview.Stem("beacon", c.Stem) {
			return errors.New("stem unavailable")
		}
		if c.Section != x.last.Section {
			if err := x.preview.Section(c.Section); err != nil {
				return err
			}
			x.transition = x.preview.Status().Boundary
			if x.transition == 0 {
				x.transition = x.host.Mixer().Transport()
			}
		}
	} else {
		mx := x.host.Mixer()
		ear := mathx.Vec2{X: float32(c.Listener)}
		sp := audio.Spatial{Min: 1, Max: 10, Width: 0.85, Rolloff: audio.DefaultRolloff()}
		gain, pan := sp.At(ear, mathx.Vec2{})
		zone := audio.AudioZone2D{Area: mathx.Rect{X: 0, Y: -4, W: 8, H: 8}, EdgeWidth: 2}
		weight := zone.WeightAt(ear)
		x.zone = ""
		if weight > 0 {
			x.zone = "tunnel"
		}
		x.attenuation = gain
		radio, _ := mx.Bus("radio")
		echo, _ := mx.Bus("echo")
		if !mx.SetGain(x.voice, gain, .025) || !mx.SetPan(x.voice, pan) || !mx.SetSend(radio, echo, float32(c.Send)*weight/100, .08) {
			return errors.New("mixer queue full")
		}
		if c.Snapshot != x.last.Snapshot {
			if c.Snapshot {
				preset, _ := audio.SnapshotPreset("pause")
				h, err := x.host.PreviewMix(preset, 1)
				if err != nil {
					return err
				}
				x.snapshot = h
			} else {
				x.snapshot.Release()
			}
		}
	}
	x.last = c
	return nil
}
func (x *audition) render(c settings) (result, error) {
	if err := x.controls(c); err != nil {
		return result{}, err
	}
	mx := x.host.Mixer()
	var block [8192]float32
	mx.Mix(block[:])
	peak, rms := mx.Meters(0)
	out := result{Zone: x.zone, Gain: x.attenuation, Peak: peak, RMS: rms, Frame: mx.Transport(), Transition: x.transition}
	if c.Lesson == "music" {
		status := x.preview.Status()
		if status.Message != "" {
			return out, fmt.Errorf("music: %s", status.Message)
		}
		out.Section = status.Section
		if status.Next != "" {
			out.Route = status.Next
		}
	} else {
		echo, _ := mx.Bus("echo")
		_, out.Wet = mx.Meters(echo)
	}
	out.Sound = make([]byte, 4*len(block))
	for i, v := range block {
		binary.LittleEndian.PutUint32(out.Sound[4*i:], math.Float32bits(v))
	}
	return out, nil
}
