package audio

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/scene"
)

func TestPortalMusicTransfersOnlyTheActiveLoop(t *testing.T) {
	m := &Module{}
	clip := ids.AssetID{Hi: 1}
	old := engine.NewWorld("foundry")
	next := engine.NewWorld("cavern")
	src, dst := NewService(m, nil, old), NewService(m, nil, next)
	old.SetService(ServiceID, src)
	next.SetService(ServiceID, dst)
	src.music, src.musicClip = mix.VoiceID{Gen: 1}, clip
	loop, fx := make(chan struct{}), make(chan struct{})
	src.recs = []voiceRec{{id: src.music, music: true, cancel: loop}, {id: mix.VoiceID{Index: 1, Gen: 1}, cancel: fx}}
	want := src.CurrentMusic()
	restore := src.HoldPortalMusic()
	restore(old)
	if src.CurrentMusic() != want || src.inheritedMusic {
		t.Fatal("failed transition did not restore source")
	}
	transfer := src.HoldPortalMusic()
	src.close()
	transfer(next)
	transfer(next)
	if len(src.recs) != 0 || len(dst.recs) != 1 || dst.Music(clip, 1) != want || !dst.Playing(want) {
		t.Fatal("lost or duplicated the theme")
	}
	select {
	case <-fx:
	default:
		t.Fatal("old effect was retained")
	}
	select {
	case <-loop:
		t.Fatal("stream feeder stopped during transfer")
	default:
	}
	dst.close()
	select {
	case <-loop:
	default:
		t.Fatal("stream leaked after Stop")
	}
}

func TestMusicPriorityAcrossLegacyVoices(t *testing.T) {
	s, mx, _, clip := stereoFixture(t)
	defer s.close()
	theme := s.Music(clip, 0)
	block := make([]float32, 1024)
	mx.Mix(block)
	play := func(priority int64) Sound {
		t.Helper()
		h := s.Play(clip, Options{Volume: .01, Bus: BusSfx, Loop: true, Priority: priority}, scene.NodeHandle{})
		mx.Mix(block)
		if h == 0 || !mx.Live(h.voice()) {
			t.Fatal(priority, h)
		}
		return h
	}
	first := play(99)
	play(100)
	play(101)
	play(99)
	if mx.Live(first.voice()) || !mx.Live(theme.voice()) || mx.Active() != 4 {
		t.Fatal("lost music before lower-priority voice")
	}
	play(101)
	if !mx.Live(theme.voice()) {
		t.Fatal("did not replace the remaining lower-priority voice")
	}
	play(100)
	if mx.Live(theme.voice()) {
		t.Fatal("oldest voice at priority 100 was not replaced")
	}
}
