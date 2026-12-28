package audio

import (
	"math"
	"testing"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

func TestReplayOneMusicLoop(t *testing.T) {
	s, m, _, clip := stereoFixture(t)
	s.world.SetService(ServiceID, s)
	s.world.SetReplaying(true)
	if id := s.Music(clip, 0); id != 0 {
		t.Fatal("voice during seek")
	}
	out := make([]float32, 960)
	m.Mix(out)
	if m.Active() != 0 {
		t.Fatal("mixer was not silent")
	}
	at := persistence.LoopPosition{Clip: clip, Seconds: .05}
	s.world.SetReplaying(false)
	if err := s.ResumeLoop(at); err != nil {
		t.Fatal(err)
	}
	m.Mix(out)
	got := s.LoopPosition()
	if got.Clip != clip || math.Abs(got.Seconds-.06) > .0001 || m.Active() != 1 {
		t.Fatal(got, m.Active())
	}
	release := s.HoldPortalMusic()
	if release == nil || s.LoopPosition() != got {
		t.Fatal("portal lost playhead")
	}
	release(s.world)
	if err := s.ResumeLoop(got); err != nil {
		t.Fatal(err)
	}
	m.Mix(out)
	if m.Active() != 1 {
		t.Fatal("duplicated loop", m.Active())
	}
	id := s.CurrentMusic()
	if err := s.ResumeLoop(at); err != nil {
		t.Fatal(err)
	}
	m.Mix(out)
	if s.CurrentMusic() != id || m.Active() != 1 || math.Abs(s.LoopPosition().Seconds-.06) > .0001 {
		t.Fatal("seek replaced the music voice", s.LoopPosition(), m.Active())
	}
	if err := s.ResumeLoop(persistence.LoopPosition{}); err != nil {
		t.Fatal(err)
	}
	m.Mix(out)
	if m.Active() != 0 {
		t.Fatal("music after stop")
	}
	c := &Clip{Mem: &mix.Memory{Rate: 1000, PCM: make([]float32, 2000), Channels: 1, LoopStart: 300, LoopEnd: 1200}}
	if f := loopFrame(c, 2.2); f != 400 {
		t.Fatal(f)
	}
}
