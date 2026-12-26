package narrative

import (
	access "go.akarpov.ru/aego/contracts/accessibility"
	"go.akarpov.ru/aego/contracts/localization"
	"go.akarpov.ru/aego/contracts/voiceover"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/scene"
)

// Presentation handles belong to the live mixer. A checkpoint never owns one.
type performance struct {
	token        int64
	take         dialogue.Take
	voice        voiceover.Handle
	reading      bool
	readerPlayer int
	textLanguage string
	captionStart int64
}

func (s *Service) stopVoice(i int) {
	v := s.voices[i]
	s.voices[i] = performance{}
	if v.voice != 0 {
		if p, ok := engine.ServiceOf[voiceover.Player](s.world, voiceover.ServiceID); ok {
			p.StopVoice(v.voice)
		}
	}
	if v.reading {
		if reader, ok := engine.ServiceOf[access.LineReader](s.world, access.LineService); ok {
			reader.EndLine(v.readerPlayer)
		}
	}
}

func (s *Service) silence() {
	for i := range s.voices {
		s.stopVoice(i)
	}
}

// On restore the subtitle clock continues. Only an explicit request replays a heard line.
func (s *Service) restored() {
	s.silence()
	for i := range s.sessions {
		x := &s.sessions[i]
		if x.run != nil && x.run.Phase() == dialogue.Line {
			s.voices[i].token = x.token
		}
	}
}

func (s *Service) present(i int) {
	x := &s.sessions[i]
	v := &s.voices[i]
	if v.token == x.token || v.token == 0 && x.run.Phase() != dialogue.Line {
		return
	}
	s.stopVoice(i)
	if x.run.Phase() != dialogue.Line {
		return
	}
	v.token = x.token
	if s.world.Replaying() {
		return
	}
	tr, ok := engine.ServiceOf[localization.Lines](s.world, localization.ServiceID)
	if !ok || tr.Language() == "" {
		return
	}
	line := x.run.CurrentLine()
	v.textLanguage = tr.Language()
	if player, ok := engine.ServiceOf[voiceover.Player](s.world, voiceover.ServiceID); ok {
		for j := 0; ; j++ {
			tag := tr.LanguageAt(j)
			if tag == "" {
				break
			}
			t, found := x.graph.ActiveTake(line.LineID, tag)
			if !found {
				continue
			}
			if h := player.StartVoice(t.Clip); h != 0 {
				v.voice, v.take = h, t
				s.interruptSpeech()
				return
			}
		}
	}
	if reader, ok := engine.ServiceOf[access.LineReader](s.world, access.LineService); ok {
		text, tag := tr.Phrase(line.TextKey)
		if tag != "" {
			v.readerPlayer = i
			v.reading = reader.ReadLine(i, tag, text)
		}
	}
}

func (s *Service) interruptSpeech() {
	if prompt, ok := engine.ServiceOf[access.SpeechInterrupt](s.world, access.LineService); ok {
		prompt.StopSpeech()
	}
}

func (s *Service) VoiceLanguage(owner scene.NodeHandle, run int64) string {
	x := s.lookup(owner, run)
	if x == nil {
		return ""
	}
	return s.voices[x.run.Ticket().Player].take.Language
}

func (s *Service) Voiced(i int) bool {
	if uint(i) >= uint(len(s.voices)) {
		return false
	}
	if s.overdub {
		return true
	}
	v := s.voices[i]
	if v.voice == 0 {
		return false
	}
	p, ok := engine.ServiceOf[voiceover.Player](s.world, voiceover.ServiceID)
	return ok && p.VoicePlaying(v.voice)
}

func (s *Service) RestartVoice(owner scene.NodeHandle, run, token, player int64) bool {
	x := s.lookup(owner, run)
	if x == nil || x.token != token || int64(x.run.Ticket().Player) != player || x.run.Phase() != dialogue.Line || !s.sc.EffectiveEnabled(owner) || s.world.Replaying() {
		return false
	}
	i := int(player)
	s.stopVoice(i)
	s.present(i)
	v := &s.voices[i]
	if v.voice == 0 && !v.reading {
		return false
	}
	// Replaying a take shifts its cues locally, without extending the response window.
	v.captionStart = x.lineTicks
	return true
}
