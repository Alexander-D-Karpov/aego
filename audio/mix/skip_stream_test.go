package mix

import "testing"

func TestLocalSkipDuringWrite(t *testing.T) {
	for _, extra := range []int{0, 8} {
		s := NewStream(rate, 1, 16)
		s.Ring.Write([]float32{.01, .02, .03})
		m := newMixer(t)
		id := m.Play(PlayParams{Stream: s, Gain: 1})
		m.Mix(nil)

		// Suspend the producer after copying a block but before publishing its tail.
		r := s.Ring
		r.writing.Add(1)
		copy(r.buf[3:], []float32{.04, .05, .06, .07, .08})
		m.Skip(5)
		m.Skip(extra)
		if n := s.TakeSkip(); n != 0 {
			t.Fatalf("posted a skip of %d frames before the pending write finished", n)
		}
		before := m.Position(id)
		if out := render(m, 1); out[0] != 0 || m.Position(id) != before || !s.Held() {
			t.Fatal("rendering overtook the pending write")
		}
		r.tail.Store(8)
		r.writing.Add(-1)

		out := render(m, 1)
		if s.Held() {
			t.Fatal("stream still held after the pending write finished")
		}
		if extra == 0 {
			if out[0] != .06*m.voices[0].gl || s.TakeSkip() != 0 {
				t.Fatalf("lost the unskipped suffix of the pending write: %v", out)
			}
			continue
		}
		if out[0] != 0 || r.Len() != 0 || m.Position(id) != before {
			t.Fatalf("played a stale block: %v", out)
		}
		if r.Write([]float32{.09}) != 0 {
			t.Fatal("accepted stale PCM before the producer handled the skip")
		}
		if n := s.TakeSkip(); n != 4 {
			t.Fatalf("feeder skip = %d, want 4 after 8 published frames plus interpolation history", n)
		}
		if r.Write([]float32{.13, .14, .15, .16}) != 4 {
			t.Fatal("corrected block refused")
		}
		if out = render(m, 1); out[0] != .14*m.voices[0].gl {
			t.Fatalf("wrong first frame after resume: %v", out)
		}
	}
}

func TestStreamConsumerOwnership(t *testing.T) {
	m, err := New(Config{SampleRate: rate, Voices: 1})
	if err != nil {
		t.Fatal(err)
	}
	s := NewStream(rate, 1, 8)
	old := m.Play(PlayParams{Memory: dc(.2, 64), Gain: 1, Priority: 1})
	rejected := m.Play(PlayParams{Stream: s, Gain: 1})
	m.Mix(nil)
	if !rejected.Valid() || m.Live(rejected) || !m.Live(old) {
		t.Fatal("low priority play should be rejected")
	}
	sender, err := NewRemoteStreamSender(s)
	if err != nil {
		t.Fatal("rejected play retained the ring", err)
	}
	replacement := m.ReplaceStream(old, PlayParams{Stream: s, Gain: 1}, 0, false)
	m.Mix(nil)
	if !replacement.Valid() || m.Live(replacement) || !m.Live(old) {
		t.Fatal("remote consumer should prevent replacement without disturbing the old voice")
	}
	if err := sender.Close(); err != nil {
		t.Fatal(err)
	}
	id := m.ReplaceStream(old, PlayParams{Stream: s, Gain: 1}, 0, false)
	m.Mix(nil)
	if !m.Live(id) || m.Live(old) {
		t.Fatal("failed to claim released stream")
	}
	if _, err := NewRemoteStreamSender(s); err != ErrRemoteStream {
		t.Fatal("second consumer accepted", err)
	}
	m.Skip(16)
	m.Kill(id)
	m.Mix(nil)
	if s.Held() || s.Ring.consumer.Load() != nil {
		t.Fatal("killed voice retained the ring or held its producer")
	}
}
