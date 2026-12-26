package narrative

import (
	"math"

	"go.akarpov.ru/aego/contracts/cinematic"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/scene"
)

const maxSequenceSounds = 32

type cueKey struct {
	run         int64
	iteration   int
	track, clip string
}
type liveCue struct {
	key      cueKey
	cue      cinematic.SoundCue
	id       uint64
	resolved bool
	failed   bool
	failedAt media.Tick
}

func (s *Service) requestCue(x *performanceSlot, target scene.NodeHandle, v sequence.Sample) {
	t := s.world.Time
	st := x.run.Snapshot()
	if x.paused || x.skip || x.token != 0 || st.Skip || st.Phase != sequence.Playing || s.world.Replaying() || !enabledRole(s.sc, target) || t.ManualPaused() || t.Barrier() || len(s.requests) >= maxSequenceSounds {
		return
	}
	speed := v.Speed
	if !x.score.Unscaled() {
		if t.Paused() {
			return
		}
		speed *= t.Scale()
	}
	if speed < .25 || speed > 4 {
		return
	}
	cue := cinematic.SoundCue{Asset: v.Asset, Target: target, Kind: v.Kind, Bus: v.Mix.Bus, Source: v.Source, Gain: min(4, max(0, v.Weight*v.Value)), Pan: v.Mix.Pan, Speed: float32(speed), Spatial: v.Mix.Spatial}
	s.requests = append(s.requests, liveCue{key: cueKey{x.id, st.Iteration, v.Track, v.Clip}, cue: cue})
}

func (s *Service) clearCues() {
	s.requests = s.requests[:0]
	s.mixCues()
}

// Only the presentation pass starts audio. Keep the selected language until the next clip.
func (s *Service) mixCues() {
	if len(s.requests) == 0 && len(s.sounding) == 0 {
		return
	}
	mixer, ok := engine.ServiceOf[cinematic.TrackMixer](s.world, cinematic.TrackMixerID)
	s.overdub = false
	if !ok {
		s.sounding = s.sounding[:0]
		return
	}
	for i := range s.sounding {
		old := &s.sounding[i]
		for j := range s.requests {
			next := &s.requests[j]
			if old.key != next.key || next.cue.Source < old.cue.Source {
				continue
			}
			next.cue.Asset = old.cue.Asset
			next.resolved, next.failed, next.failedAt = old.resolved, old.failed, old.failedAt
			if old.id == 0 {
				break
			}
			at, live := mixer.SyncCue(old.id, next.cue.Gain, next.cue.Speed)
			if live && (at < 0 || math.Abs(at-float64(next.cue.Source)/float64(media.Second)) < .06*max(1, float64(next.cue.Speed))) {
				next.id, old.id = old.id, 0
			}
			break
		}
		if old.id != 0 {
			mixer.StopCue(old.id)
		}
	}
	for i := range s.requests {
		c := &s.requests[i]
		if c.id == 0 && (!c.failed || c.cue.Source-c.failedAt >= media.Second/4) {
			if !c.resolved {
				c.resolved = true
				c.cue.Asset = s.localizedMedia(c.cue.Asset)
			}
			c.id = mixer.StartCue(c.cue)
			c.failed = c.id == 0
			if c.failed {
				c.failedAt = c.cue.Source
			} else if c.cue.Kind == "voice" {
				s.interruptSpeech()
			}
		}
		if c.id != 0 && c.cue.Kind == "voice" {
			s.overdub = true
		}
	}
	s.sounding, s.requests = s.requests, s.sounding[:0]
}
