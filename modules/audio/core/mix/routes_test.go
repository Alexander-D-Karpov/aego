package mix

import (
	"math"
	"slices"
	"testing"

	"go.akarpov.ru/aego/modules/audio/core/dsp"
)

func routing(pre bool, room dsp.Room) []BusDesc {
	return []BusDesc{
		{ID: "main"}, {ID: "fx", Parent: "main"}, {ID: "return", Parent: "main"},
		{ID: "pipe", Parent: "fx", Sends: []Send{{To: "return", Gain: 1, Pre: pre, Room: room}}},
		{ID: "drip", Parent: "main", Sends: []Send{{To: "return", Gain: 1, Room: room}}},
	}
}

func TestSendRejection(t *testing.T) {
	for _, tc := range []struct {
		i  int
		to string
	}{{2, "drip"}, {2, "pipe"}, {1, "pipe"}, {0, "return"}, {3, "missing"}, {3, "pipe"}, {3, "fx"}, {3, "return"}} {
		desc := routing(false, dsp.Room{})
		desc[tc.i].Sends = append(desc[tc.i].Sends, Send{To: tc.to, Gain: .5})
		if _, err := New(Config{SampleRate: rate, Buses: desc}); err == nil {
			t.Fatal(tc)
		}
	}
}
func TestPrePostAndAutomation(t *testing.T) {
	for _, pre := range []bool{true, false} {
		m := newMixer(t, routing(pre, dsp.Room{})...)
		for i, g := range []float32{.8, .5, .25, .5} {
			m.SetBusLayer(3, uint8(i), g, .02)
		}
		m.Play(PlayParams{Memory: dc(.5, 4096), Loop: true, Gain: 1, Bus: 3})
		check := func(g float32) {
			t.Helper()
			pcm := render(m, rate/10)
			sample := float64(pcm[len(pcm)-1])
			if math.Abs(sample-float64(g)*.5*math.Sqrt(.5)) > 1e-6 {
				t.Fatal("gain", pre, g, sample)
			}
		}
		want := float32(.1)
		if pre {
			want = .15
		}
		check(want)
		if math.Abs(float64(m.BusGain(3))-.05) > 1e-6 {
			t.Fatal(m.BusGain(3))
		}
		for _, id := range []int{1, 3} {
			m.SetBusMute(id, true)
			check(0)
			m.SetBusMute(id, false)
			check(want)
		}
		if m.SetSend(3, 0, .1, 0) || m.SetSend(3, 2, float32(math.NaN()), 0) || !m.SetSend(3, 2, 0, .02) {
			t.Fatal("send validation")
		}
		check(.05)
	}
}

func TestRoomSourceIsolation(t *testing.T) {
	room, _ := dsp.RoomPreset("hall")
	play := func(pipe, drip bool, muted int) []float32 {
		m := newMixer(t, routing(true, room)...)
		mem := dc(.4, 64)
		if pipe {
			m.Play(PlayParams{Memory: mem, Gain: 1, Bus: 3})
		}
		if drip {
			m.Play(PlayParams{Memory: mem, Gain: 1, Bus: 4})
		}
		render(m, rate/10)
		if muted >= 0 {
			m.SetBusMute(muted, true)
		}
		render(m, rate/10)
		return render(m, rate/4)
	}
	only := play(false, true, -1)
	if !slices.ContainsFunc(only, func(s float32) bool { return s != 0 }) {
		t.Fatal("no tail")
	}
	for _, b := range []int{1, 3} {
		if !slices.Equal(only, play(true, true, b)) {
			t.Fatal("shared return lost or leaked a tail", b)
		}
	}
}

func TestSendsRemoteAndSkip(t *testing.T) {
	r, _ := dsp.RoomPreset("tunnel")
	cfg := Config{SampleRate: rate, Buses: routing(false, r)}
	local, ref, c, remote := remotePair(t, cfg)
	for _, m := range []*Mixer{local, ref} {
		m.Play(PlayParams{Memory: dc(.15, 1024), Gain: 1, Loop: true, Bus: 3})
		m.SetBusLayer(3, LayerAutomation, .5, .02)
		m.SetSend(3, 2, .45, .05)
	}
	compareRemoteBlock(t, local, ref, c, remote, 7823)
	if err := remote.Skip(831); err != nil {
		t.Fatal(err)
	}
	render(ref, 831)
	compareRemoteBlock(t, local, ref, c, remote, 1024)
	if err := remote.SetSampleRate(44100); err != nil {
		t.Fatal(err)
	}
	ref.SetSampleRate(44100)
	compareRemoteBlock(t, local, ref, c, remote, 8192)
	pcm := make([]float32, 1024)
	if n := testing.AllocsPerRun(200, func() { ref.Mix(pcm) }); n != 0 {
		t.Fatalf("mix allocated %.1f per block", n)
	}
}

func TestAutomationIndependentFadeAndSeek(t *testing.T) {
	m := newMixer(t, BusDesc{ID: "master"}, BusDesc{ID: "music", Parent: "master"})
	m.Play(PlayParams{Memory: dc(.125, 512), Gain: 1, Loop: true, Bus: 1})
	render(m, rate/8)
	if !m.Automate(1, 0, 1, true) {
		t.Fatal("rejected curve")
	}
	render(m, rate/4)
	if got := m.BusGain(1); math.Abs(float64(got)-.84375) > .0001 {
		t.Fatal(got)
	}
	m.SetBusGain(1, .5)
	m.Skip(rate / 4)
	if got := m.BusGain(1); math.Abs(float64(got)-.25) > .0001 {
		t.Fatal("user override changed automation", got)
	}
	m.Automate(1, .8, .25, false)
	pcm := render(m, 1)
	if math.Abs(float64(pcm[0])-.25*.125*math.Sqrt(.5)) > .0001 {
		t.Fatal("discontinuity", pcm)
	}
	m.Skip(rate)
	if m.BusGain(1) != .4 {
		t.Fatal("settled", m.BusGain(1))
	}
	if m.Automate(1, float32(math.NaN()), 0, true) || m.Automate(1, 1, -1, false) || m.Automate(3, 0, 1, true) {
		t.Fatal("invalid transition queued")
	}
	cfg := Config{SampleRate: rate, Buses: []BusDesc{{ID: "main"}}}
	local, ref, c, remote := remotePair(t, cfg)
	for _, m := range []*Mixer{local, ref} {
		m.Play(PlayParams{Memory: dc(.1, 1024), Gain: 1, Loop: true})
		m.Automate(0, .2, .3, true)
	}
	compareRemoteBlock(t, local, ref, c, remote, 927)
	for _, m := range []*Mixer{local, ref} {
		m.Automate(0, .9, .17, true)
	}
	compareRemoteBlock(t, local, ref, c, remote, 10872)
}
