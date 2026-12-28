package play

import (
	"errors"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/engine"
)

func validLoop(v persistence.LoopPosition) bool {
	return v.Seconds >= 0 && v.Seconds <= 1e9 && (!v.Clip.IsZero() || v.Seconds == 0)
}

func (c *Controller) loopPosition() persistence.LoopPosition {
	if s, ok := engine.ServiceOf[persistence.ReplayMusic](c.world, persistence.PortalMusicID); ok {
		return s.LoopPosition()
	}
	return persistence.LoopPosition{}
}

func (c *Controller) resumeLoop(at persistence.LoopPosition) error {
	if s, ok := engine.ServiceOf[persistence.ReplayMusic](c.world, persistence.PortalMusicID); ok {
		return s.ResumeLoop(at)
	}
	if !at.Clip.IsZero() {
		return errors.New("music playback unavailable")
	}
	return nil
}

// Read the recorded cursor, since the audio device can keep advancing while Play is paused.
func (h *recording) loopAt(frame int) persistence.LoopPosition {
	if len(h.scenes) > 0 {
		i := h.sceneAt(frame)
		if frame == h.firstFrame(i) {
			return h.scenes[i].arrive.loop
		}
	}
	if frame > 0 && frame <= len(h.frames) {
		return h.frames[frame-1].loop
	}
	return persistence.LoopPosition{}
}

// FinishScrub seeks audio once on release. Local live Play keeps its continuous music across a portal.
func (c *Controller) FinishScrub() error {
	if c.hist == nil || c.hist.expected == nil || c.opening != nil || !c.Held() {
		return nil
	}
	return c.resumeLoop(c.hist.loopAt(c.cursor))
}
