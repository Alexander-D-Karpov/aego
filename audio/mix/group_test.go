package mix

import "testing"

func TestGroupRejectLeavesQueueAndCurrentMusicIntact(t *testing.T) {
	m, _ := New(Config{SampleRate: 48000, Voices: 2})
	p := PlayParams{Memory: dc(.2, 1000), Gain: 1, Pitch: 1, Loop: true}
	id := m.Play(p)
	controls := []Command{{Kind: CmdKill, Voice: id}}
	pair := []Cue{{PlayParams: p}, {PlayParams: p}}
	if m.Schedule(pair, controls, make([]VoiceID, 2)) || m.Commands().Len() != 1 {
		t.Fatal("accepted pressure")
	}
	m.Mix(nil)
	if !m.Started(id) {
		t.Fatal("lost music")
	}
	for m.Commands().Len() < queueSize-1 {
		m.SetGain(id, .2, 0)
	}
	if m.Schedule(pair[:1], controls, make([]VoiceID, 1)) || m.Commands().Len() != queueSize-1 {
		t.Fatal("partial schedule")
	}
	m.Mix(nil)
	if !m.Started(id) {
		t.Fatal("lost music")
	}
}
func TestGroupTransferKeepsPhase(t *testing.T) {
	local, ref, c, r := remotePair(t, Config{SampleRate: 48000, Voices: 4})
	p := PlayParams{Memory: dc(.2, 1000), Gain: .5, Pitch: 1, Loop: true}
	for _, m := range []*Mixer{local, ref} {
		ids := make([]VoiceID, 2)
		if !m.Schedule([]Cue{{PlayParams: p, At: 127, Seek: 301}, {PlayParams: p, At: 127, Seek: 301}}, nil, ids) {
			t.Fatal("schedule")
		}
	}
	compareRemoteBlock(t, local, ref, c, r, 1024)
}
