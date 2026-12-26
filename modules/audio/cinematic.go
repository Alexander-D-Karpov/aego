package audio

import (
	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

func (s *Service) StartCue(c cinematic.SoundCue) uint64 {
	mx := s.mixer()
	if mx == nil || c.Source < 0 || !(c.Pan >= -1 && c.Pan <= 1 && c.Gain >= 0 && c.Gain <= 4 && c.Speed >= mix.MinPitch && c.Speed <= mix.MaxPitch) || s.replaying() {
		return 0
	}
	bus, priority := BusSfx, int32(128)
	switch c.Kind {
	case "music":
		bus, priority = BusMusic, musicPriority
	case "voice":
		bus, priority = BusVoice, 192
		if s.m.voiceBus != 0 {
			bus = s.m.voiceBus
		}
	case "sound":
	default:
		return 0
	}
	if c.Bus != "" {
		idx, ok := mx.Bus(c.Bus)
		if !ok {
			return 0
		}
		bus = Bus(idx)
	}
	if int(bus) >= mx.BusCount() {
		return 0
	}
	for i := range s.recs {
		v := &s.recs[i]
		if v.stopPending && v.bus == bus {
			v.stopPending = !mx.Stop(v.id, v.stopFade)
			if v.stopPending {
				return 0
			}
		}
	}
	return uint64(s.start(&playReq{clip: c.Asset, resolved: true, owner: c.Target, volume: c.Gain, pan: c.Pan, pitch: c.Speed, prio: priority, bus: int(bus), spatial: c.Spatial, follow: c.Spatial, sp: defaultSpatial, cinematic: true, offset: c.Source}))
}

func (s *Service) SyncCue(id uint64, gain, speed float32) (float64, bool) {
	h := Sound(id)
	mx := s.mixer()
	i := s.find(h.voice())
	if i < 0 || mx == nil || !mx.Live(h.voice()) || !(gain >= 0 && gain <= 4 && speed >= mix.MinPitch && speed <= mix.MaxPitch) {
		return 0, false
	}
	r := &s.recs[i]
	if r.stopped {
		return 0, false
	}
	vol := gain * r.clipGain
	if r.spatial {
		r.volume = vol
	} else if vol != r.sentG && mx.SetGain(r.id, vol, .005) {
		r.sentG, r.volume = vol, vol
	}
	if speed != r.pitch && mx.SetPitch(r.id, speed) {
		r.pitch = speed
	}
	if !mx.Started(r.id) || r.held {
		return -1, true
	}
	return r.origin + float64(mx.Position(r.id)), true
}
func (s *Service) StopCue(id uint64) { s.Stop(Sound(id), 0) }
