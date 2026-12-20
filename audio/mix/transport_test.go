package mix

import (
	"math"
	"testing"
)

func TestQuantizedOnset(t *testing.T) {
	for _, g := range []BeatGrid{{48000, 120000, 4, 4, 0}, {44100, 137325, 6, 8, 179}} {
		m, err := New(Config{SampleRate: g.Rate, Block: 512})
		if err != nil {
			t.Fatal(err)
		}
		m.Skip(g.Rate * 5 / 4)
		now := m.Transport()
		at, ok := g.Next(now, true)
		if !ok || g.Rate == 48000 && at != 96000 {
			t.Fatal(at)
		}
		id := m.PlayAt(PlayParams{Memory: dc(.25, 1000), Gain: 1, Loop: true}, at, false)
		var out [1024]float32
		for pos := now; pos < at+1024; pos += 512 {
			m.Mix(out[:])
			for i := range 512 {
				if got, want := out[2*i] != 0, pos+uint64(i) >= at; got != want {
					t.Fatalf("sample %d want onset %d", pos+uint64(i), at)
				}
			}
			if m.Started(id) != (pos+512 > at) {
				t.Fatal(pos)
			}
		}
		if m.scheduled != 0 {
			t.Fatal(m.scheduled)
		}
	}
}

func TestTransportPauseRescheduleAndRelease(t *testing.T) {
	m, _ := New(Config{SampleRate: rate, Voices: 2})
	p := PlayParams{Memory: dc(.25, 1000), Gain: 1, Loop: true}
	a := m.PlayAt(p, 100, false)
	b := m.PlayAt(p, 55, false)
	if !m.Stop(b, 0) || !m.GainAt(a, 200, 0, 0, true, false) || !m.GainAt(a, 300, 0, 0, true, false) {
		t.Fatal("queue")
	}
	m.Skip(50)
	m.PauseAll()
	m.Skip(200)
	if m.Started(a) || m.Live(b) || m.Transport() != 50 {
		t.Fatal("advanced during pause or leaked voice")
	}
	m.ResumeAll()
	m.Skip(51)
	if !m.Started(a) || m.scheduled != 1 {
		t.Fatal(m.scheduled)
	}
	m.Skip(120)
	if !m.Live(a) || !m.CancelGain(a) {
		t.Fatal("old request fired")
	}
	m.Skip(100)
	if !m.Live(a) || m.scheduled != 0 {
		t.Fatal("cancel")
	}
	m.GainAt(a, 400, 0, 0, true, false)
	var pcm [256]float32
	m.Mix(pcm[:])
	if m.Live(a) || pcm[2*78] == 0 || pcm[2*79] != 0 || m.scheduled != 0 {
		t.Fatal("missed cut")
	}
	c := m.PlayAt(p, 600, false)
	m.GainAt(c, 600, 0, 0, true, false)
	m.Kill(c)
	m.Skip(1000)
	if m.scheduled != 0 || m.Live(c) {
		t.Fatal("retired")
	}
}

func TestTransportMixSkipRemoteAndCrossfade(t *testing.T) {
	cfg := Config{SampleRate: rate, Voices: 4, Block: 128}
	local, reference, client, remote := remotePair(t, cfg)
	skipped, _ := New(cfg)
	p := PlayParams{Memory: dc(.25, 1000), Gain: 1, Loop: true}
	var a, b VoiceID
	for _, m := range []*Mixer{local, reference, skipped} {
		a = m.Play(p)
		in := p
		in.FadeIn = .125
		b = m.PlayAt(in, 153, true)
		if !m.GainAt(a, 153, 0, .125, true, true) {
			t.Fatal("queue")
		}
	}
	for _, n := range []int{100, 53, 1, 7, 3000, 2900, 91, 32} {
		compareRemoteBlock(t, local, reference, client, remote, n)
		skipped.Skip(n)
		now := reference.Transport()
		if now != local.Transport() || now != skipped.Transport() || local.Started(b) != (now > 153) {
			t.Fatal(now, local.Started(b))
		}
		if now > 153 && now < 6153 {
			for _, m := range []*Mixer{local, reference, skipped} {
				x, y := m.VoiceGain(a), m.VoiceGain(b)
				if math.Abs(float64(x*x+y*y)-1) > 1e-5 || y <= 0 || x >= 1 && now > 155 {
					t.Fatal(now, x, y)
				}
			}
		}
	}
	if skipped.Live(a) || reference.Live(a) || !reference.Live(b) {
		t.Fatal("fade completion")
	}
}

func TestScheduledRenderAllocs(t *testing.T) {
	m, _ := New(Config{SampleRate: rate})
	p := PlayParams{Memory: dc(.2, 32), Gain: 1, Loop: true}
	var block [1024]float32
	if n := testing.AllocsPerRun(128, func() {
		id := m.PlayAt(p, m.Transport()+123, false)
		if !m.GainAt(id, m.Transport()+234, 0, 0, true, true) {
			panic("schedule")
		}
		m.Mix(block[:])
		m.Events().Pop()
	}); n != 0 {
		t.Fatal(n)
	}
}
