package audio

import (
	"aego/contracts/voiceover"
	"aego/core/ids"
)

func (s *Service) StartVoice(clip ids.AssetID) voiceover.Handle {
	if mx := s.mixer(); mx != nil {
		for i := range s.recs {
			r := &s.recs[i]
			if r.stopPending && r.bus == BusVoice {
				r.stopPending = !mx.Stop(r.id, r.stopFade)
				if r.stopPending {
					return 0
				}
			}
		}
	}
	return voiceover.Handle(s.start(&playReq{clip: clip, resolved: true, volume: 1, pitch: 1, bus: int(BusVoice), prio: 192, game: true}))
}

func (s *Service) StopVoice(id voiceover.Handle)         { s.Stop(Sound(id), 0) }
func (s *Service) VoicePlaying(id voiceover.Handle) bool { return s.Playing(Sound(id)) }
