package narrative

import (
	"math"

	access "aego/contracts/accessibility"
	"aego/contracts/localization"
	"aego/core/mediatime"
	"aego/engine"
	"aego/format/dialogue"
)

// lineTicks advances only on executed fixed ticks after the line is presented.
const maxLineTicks = 1<<48 - 1

func (s *Service) hasTrack(x *session) bool {
	return x.run != nil && x.run.Phase() == dialogue.Line && x.graph.Captions(x.run.Node()) != nil &&
		s.sc.IsAlive(x.owner) && s.sc.EffectiveEnabled(x.owner)
}

func (s *Service) HasCaptions() bool {
	for i := range s.sessions {
		if s.hasTrack(&s.sessions[i]) {
			return true
		}
	}
	return false
}

func (s *Service) CurrentCaption(player int, top bool) (access.Caption, bool) {
	var out access.Caption
	if uint(player) >= uint(len(s.sessions)) {
		return out, false
	}
	x := &s.sessions[player]
	if !s.hasTrack(x) {
		return out, false
	}
	// The engine stores FixedDelta as float64. Convert the absolute boundary once, never add rounded periods.
	p := s.voices[player]
	tick := math.Round(float64(x.lineTicks-p.captionStart) * s.world.Time.FixedDelta() * float64(mediatime.Second))
	if !(tick >= 0 && tick < 1<<63) {
		return out, false
	}
	line := x.run.CurrentLine()
	cue, ok := x.graph.Captions(line.LineID).At(mediatime.Tick(tick), top)
	if !ok {
		return out, false
	}
	if cue.Clip != "" && p.take.ID != "" && p.take.ID != cue.Clip {
		return out, false
	}
	if !cue.Sound && p.textLanguage != "" {
		if tr, ok := engine.ServiceOf[localization.Lines](s.world, localization.ServiceID); ok && tr.Language() != p.textLanguage {
			cue.Key = line.TextKey
		}
	}
	speaker := cue.Speaker
	if speaker == "" && !cue.Sound {
		speaker = line.NameKey
	}
	return access.Caption{ID: cue.ID, Key: cue.Key, SpeakerKey: speaker, Sound: cue.Sound, Alignment: cue.Style, Priority: cue.Priority}, true
}
