package audio

import (
	"errors"
	"math"

	"go.akarpov.ru/aego/contracts/persistence"
)

var _ persistence.ReplayMusic = (*Service)(nil)

func loopFrame(c *Clip, seconds float64) int64 {
	var rate int
	var frames, lo, hi int64
	if m := c.Mem; m != nil {
		rate, frames, lo, hi = m.Rate, m.Frames(), m.LoopStart, m.LoopEnd
	} else if a := c.Art; a != nil {
		rate, frames, lo, hi = a.Rate, a.Frames, a.LoopStart, a.LoopEnd
	}
	if hi <= 0 || hi > frames {
		hi = frames
	}
	if lo < 0 || lo >= hi {
		lo = 0
	}
	if hi <= 0 || rate <= 0 || !(seconds >= 0 && seconds <= 1e9) {
		return 0
	}
	pos := int64(math.Round(seconds * float64(rate)))
	if pos >= hi {
		pos = lo + (pos-lo)%(hi-lo)
	}
	return pos
}

func (s *Service) LoopPosition() persistence.LoopPosition {
	if !s.heldLoop.Clip.IsZero() {
		return s.heldLoop
	}
	i := s.find(s.music)
	if s.score != nil || i < 0 || s.recs[i].stopped || s.musicClip.IsZero() {
		return persistence.LoopPosition{}
	}
	return persistence.LoopPosition{Clip: s.musicClip, Seconds: float64(s.Position(s.CurrentMusic()))}
}

// ResumeLoop publishes one music voice after silent reconstruction. Adaptive scores own their transport.
func (s *Service) ResumeLoop(at persistence.LoopPosition) error {
	if s.replaying() || s.score != nil {
		return nil
	}
	if !(at.Seconds >= 0 && at.Seconds <= 1e9) {
		return errors.New("invalid music position")
	}
	if at.Clip.IsZero() {
		s.StopMusic(0)
		return nil
	}
	mx := s.mixer()
	if mx == nil {
		return errNoOutput
	}
	if i := s.find(s.music); i >= 0 && !s.recs[i].stopped && s.musicClip == at.Clip {
		if s.LoopPosition() == at {
			return nil
		}
		clip, err := s.m.clip(s.resolver(), at.Clip)
		if err != nil {
			return err
		}
		if clip.Mem != nil {
			if !mx.SeekMemory(s.music, loopFrame(clip, at.Seconds)) {
				return errors.New("music seek queue full")
			}
			return nil
		}
	}
	s.StopMusic(0)
	req := playReq{clip: at.Clip, bus: int(BusMusic), volume: 1, pitch: 1, loop: true, prio: musicPriority, music: true, resumeLoop: true, loopSeconds: at.Seconds}
	id := s.start(&req).voice()
	if !id.Valid() {
		return errors.New("cannot resume recorded music loop")
	}
	s.music, s.musicClip, s.inheritedMusic = id, at.Clip, false
	return nil
}
