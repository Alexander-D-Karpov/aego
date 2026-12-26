package audio

import (
	"io"
	"math"

	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/modules/audio/core/codec"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

// movieDecoder exposes only the requested interval, including when the mixer skips a muted stretch.
type movieDecoder struct {
	track   cinematic.AudioTrack
	at      int64
	scratch [4096]int16
}

func (d *movieDecoder) Info() codec.Info {
	return codec.Info{Channels: d.track.Channels, SampleRate: d.track.Rate, Frames: d.track.End - d.track.Start}
}
func (d *movieDecoder) SeekFrame(frame int64) error {
	if frame < 0 || frame > d.track.End-d.track.Start {
		return io.ErrUnexpectedEOF
	}
	d.at = frame
	return nil
}
func (d *movieDecoder) Close() error { return nil }

func (d *movieDecoder) Read(dst []float32) (int, error) {
	ch := d.track.Channels
	left := d.track.End - d.track.Start - d.at
	if left <= 0 {
		return 0, io.EOF
	}
	n := int(min(left, int64(min(len(dst), len(d.scratch))/ch)))
	if n == 0 {
		return 0, nil
	}
	frames, err := d.track.Reader.ReadPCM(d.scratch[:n*ch], d.track.Start+d.at)
	if frames < 0 || frames > n {
		return 0, io.ErrUnexpectedEOF
	}
	for i, v := range d.scratch[:frames*ch] {
		dst[i] = float32(v) * (1.0 / 32768)
	}
	d.at += int64(frames)
	return frames, err
}

func (s *Service) PlayVideoSound(t cinematic.AudioTrack) uint64 {
	mx := s.mixer()
	if mx == nil || t.Reader == nil || t.Channels < 1 || t.Channels > 2 || t.Rate < 8000 || t.Rate > 192000 || t.Start < 0 || t.End <= t.Start || !(t.Gain >= 0 && t.Gain <= 1) || s.replaying() {
		return 0
	}
	bus := s.m.voiceBus
	if bus == 0 {
		bus = BusVoice
	}
	if int(bus) >= mx.BusCount() {
		return 0
	}
	for i := range s.recs {
		r := &s.recs[i]
		if r.bus == bus && r.stopPending {
			r.stopPending = !mx.Stop(r.id, r.stopFade)
			if r.stopPending {
				return 0
			}
		}
	}
	stream := mix.NewStream(t.Rate, t.Channels, t.Rate/4)
	cancel := make(chan struct{})
	decoder := &movieDecoder{track: t}
	codec.Stream(decoder, stream, codec.StreamOptions{Chunk: 2048}, cancel)
	id := mx.Play(mix.PlayParams{Bus: int(bus), Gain: t.Gain, Pitch: 1, Priority: 192, Stream: stream})
	if !id.Valid() {
		close(cancel)
		return 0
	}
	s.born++
	r := voiceRec{id: id, bus: bus, volume: t.Gain, clipGain: 1, sentG: t.Gain, pitch: 1, born: s.born, cancel: cancel, game: true, length: float32(t.End-t.Start) / float32(t.Rate)}
	if s.wantPause(&r) {
		r.held = mx.Pause(id)
	}
	s.recs = append(s.recs, r)
	return uint64(soundFor(id))
}

func (s *Service) VideoSoundPosition(id uint64) (float64, bool) {
	mx := s.mixer()
	h := Sound(id)
	if mx == nil || !mx.Live(h.voice()) || !s.Playing(h) {
		return 0, false
	}
	return float64(mx.Position(h.voice())), true
}
func (s *Service) VideoSoundGain(id uint64, gain float32) {
	if gain < 0 || gain > 1 || math.IsNaN(float64(gain)) {
		return
	}
	if i := s.find(Sound(id).voice()); i >= 0 && s.recs[i].sentG != gain {
		if mx := s.mixer(); mx != nil && mx.SetGain(s.recs[i].id, gain, 0) {
			s.recs[i].sentG = gain
			s.recs[i].volume = gain
		}
	}
}
func (s *Service) StopVideoSound(id uint64) { s.Stop(Sound(id), 0) }
