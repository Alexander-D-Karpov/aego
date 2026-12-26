package narrative

import (
	"go.akarpov.ru/aego/contracts/portrait"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine"
)

func (s *Service) Portrait(owner ids.NodeID, seat int, slot string, reduced bool) (portrait.Face, bool) {
	var empty portrait.Face
	if s == nil || s.sc == nil || owner.IsZero() || seat < -1 || seat >= len(s.sessions) {
		return empty, false
	}
	var current *session
	for i := range s.sessions {
		x := &s.sessions[i]
		if seat >= 0 && i != seat || x.run == nil || x.run.Done() || s.sc.ID(x.owner) != owner || !s.sc.EffectiveEnabled(x.owner) {
			continue
		}
		if current != nil {
			return empty, false
		}
		current = x
	}
	if current == nil {
		return empty, false
	}
	p, local := current.run.SpeakerAt(s.presentationTick(current))
	if p.Portrait.Sprite.IsZero() || slot != "active" && slot != p.Position {
		return empty, false
	}
	face := portrait.Face{Sprite: p.Portrait.Sprite, Mirror: p.Mirror}
	if !reduced && !p.Portrait.Animation.IsZero() && s.world != nil {
		if sampler, ok := engine.ServiceOf[portrait.Frames](s.world, portrait.AnimationService); ok {
			seconds := float64(local) / float64(mediatime.Second)
			if id, ok := sampler.SpriteFrame(p.Portrait.Animation, seconds); ok {
				face.Sprite = id
			}
		}
	}
	return face, true
}
