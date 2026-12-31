package mix

import (
	"math"
	"testing"
)

func TestDuckingOverlappingLines(t *testing.T) {
	buses := []BusDesc{{ID: "main"}, {ID: "music", Parent: "main", Duck: &Ducking{Source: "voice", Gain: .25, Attack: .02, Hold: .03, Release: .04}}, {ID: "voice", Parent: "main"}}
	m := newMixer(t, buses...)
	m.Play(PlayParams{Memory: dc(.2, 1024), Gain: 1, Bus: 1, Loop: true})
	say := func(v float32) VoiceID {
		return m.Play(PlayParams{Memory: dc(v, 1024), Gain: 1, Bus: 2, Loop: true})
	}
	check := func(frames int, want float32, pcm bool) {
		t.Helper()
		samples := render(m, frames)
		g, h := m.DuckLevel(1)
		if math.Abs(float64(g-want)) > .002 {
			t.Fatalf("gain %f want %f hold=%d", g, want, h)
		}
		if pcm && math.Abs(float64(samples[len(samples)-1])-float64(g)*.2*math.Sqrt(.5)) > 1e-5 {
			t.Fatal("unexpected backing gain", samples[len(samples)-1], g)
		}
	}
	check(rate/20, 1, true)
	zero := say(0)
	check(rate/10, 1, true)
	m.Kill(zero)
	a := say(.15)
	check(rate/100, .625, false)
	b := say(.1)
	check(rate/100, .25, false)
	m.Kill(a)
	check(rate/8, .25, false)
	m.SetBusMute(2, true)
	check(rate/50, .25, true)
	check(rate/50, .4375, true)
	check(rate/30, 1, true)
	m.SetBusMute(2, false)
	check(rate/20, .25, false)
	m.SetDucking(1, false)
	check(rate/20, 1, false)
	m.SetDucking(1, true)
	check(rate/20, .25, false)
	m.Kill(b)
	check(rate/10, 1, true)
}

func TestDuckingValidation(t *testing.T) {
	for _, src := range []string{"master", "music", "missing"} {
		_, err := New(Config{SampleRate: rate, Buses: []BusDesc{{ID: "master"}, {ID: "music", Parent: "master", Duck: &Ducking{Source: src}}}})
		if err == nil {
			t.Fatal(src)
		}
	}
}

func TestDuckingRemote(t *testing.T) {
	cfg := Config{SampleRate: rate, Buses: []BusDesc{{ID: "main"}, {ID: "music", Parent: "main", Duck: &Ducking{Source: "voice", Gain: .15, Attack: .02, Hold: .03, Release: .04}}, {ID: "voice", Parent: "main"}}}
	local, ref, c, remote := remotePair(t, cfg)
	for _, m := range []*Mixer{local, ref} {
		m.Play(PlayParams{Memory: dc(.2, 8000), Gain: 1, Bus: 1, Loop: true})
		m.Play(PlayParams{Memory: dc(.1, 8000), Gain: 1, Bus: 2})
	}
	compareRemoteBlock(t, local, ref, c, remote, 4567)
	for _, m := range []*Mixer{local, ref} {
		m.SetDucking(1, false)
	}
	compareRemoteBlock(t, local, ref, c, remote, 4000)
}
