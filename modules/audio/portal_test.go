package audio

import (
	"testing"

	"aego/audio/mix"
	"aego/core/ids"
	"aego/engine"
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
