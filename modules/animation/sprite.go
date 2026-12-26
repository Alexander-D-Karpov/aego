package animation

import (
	"math"

	"go.akarpov.ru/aego/contracts/portrait"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/animation/anim"
)

var _ portrait.Frames = (*Service)(nil)

func (s *Service) SpriteFrame(id ids.AssetID, seconds float64) (ids.AssetID, bool) {
	if s == nil || s.scene == nil || id.IsZero() {
		return ids.AssetID{}, false
	}
	return rootSprite(s.m.clip(s.scene.Resolver(), id), seconds)
}

func rootSprite(c *anim.Clip, seconds float64) (ids.AssetID, bool) {
	if c == nil || !(seconds >= 0) || math.IsInf(seconds, 1) {
		return ids.AssetID{}, false
	}
	for i := range c.Tracks {
		t := &c.Tracks[i]
		if t.Target == "" && t.Property == anim.SpriteProp {
			local, _ := c.Local(c.Loop, seconds)
			var sampler anim.Sampler
			sprite := sampler.Track(c, i, local).A
			return sprite, !sprite.IsZero()
		}
	}
	return ids.AssetID{}, false
}
