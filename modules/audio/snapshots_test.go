package audio

import (
	"math"
	"testing"

	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/scene"
)

func TestSnapshotOrderInterruptAndRelease(t *testing.T) {
	s, mx, _, _ := stereoFixture(t)
	empty := scene.NodeHandle{}
	owner := s.scene.Create(s.scene.Root(), "Radio")
	s.scene.Flush()
	v, _ := SnapshotPreset("conversation")
	v.In = Transition{Seconds: 1}
	v.Levels = []BusLevel{{"music", .5}, {"sfx", .75}}
	tone := &mix.Memory{Rate: 48000, Channels: 1, PCM: []float32{.2, .2, .2, .2}}
	mx.Play(mix.PlayParams{Memory: tone, Gain: 1, Bus: 1, Loop: true})
	out := make([]float32, 96000)
	measure := func(n int, music, sfx float32) {
		t.Helper()
		mx.Mix(out[:2*n])
		if math.Abs(float64(mx.BusGain(1)-music)) > .001 || math.Abs(float64(mx.BusGain(2)-sfx)) > .001 || math.Abs(float64(out[2*n-1])-float64(music)*.2*math.Sqrt(.5)) > .0001 {
			t.Fatalf("gain %.5f/%.5f expected %.5f/%.5f, last PCM %.6f", mx.BusGain(1), mx.BusGain(2), music, sfx, out[2*n-1])
		}
	}
	a, err := s.ApplyMix(owner, v, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	v.Levels[0].Gain = 3
	measure(24000, .75, .875)
	p, _ := SnapshotPreset("pause")
	p.Levels = []BusLevel{{"music", .2}}
	b, err := s.ApplyMix(empty, p, 5, .5)
	if err != nil {
		t.Fatal(err)
	}
	measure(1, .75, .875)
	measure(24000, .35, .75)
	if !b.SetWeight(1) || b.SetWeight(float32(math.NaN())) {
		t.Fatal("bad weight handling")
	}
	measure(12000, .2, .75)
	mx.SetBusGain(1, .5)
	measure(12000, .1, .75)
	var names []string
	s.m.EachContribution(1, func(c MixContribution) { names = append(names, c.Name) })
	if len(names) != 2 || names[0] != "conversation" || names[1] != "pause" {
		t.Fatal(names)
	}
	if !a.Release() || a.Release() || a.SetWeight(1) {
		t.Fatal("stale handle")
	}
	measure(20000, .1, 1)
	if !b.Release() {
		t.Fatal("lost higher priority layer")
	}
	measure(20000, .5, 1)
	c, err := s.ApplyMix(owner, p, 5, 1)
	if err != nil {
		t.Fatal(err)
	}
	p.Levels[0].Gain = .6
	d, err := s.ApplyMix(empty, p, 5, 1)
	if err != nil {
		t.Fatal(err)
	}
	measure(12000, .3, 1)
	d.Release()
	measure(22000, .1, 1)
	s.scene.Destroy(owner)
	s.pruneMix(false)
	if c.Active() {
		t.Fatal("orphaned owner")
	}
	measure(22000, .5, 1)
}

func TestSnapshotLimitsAndRetry(t *testing.T) {
	s, mx, _, _ := stereoFixture(t)
	p, _ := SnapshotPreset("room")
	var h SnapshotHandle
	for range maxSnapshots {
		var err error
		h, err = s.ApplyMix(scene.NodeHandle{}, p, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ApplyMix(scene.NodeHandle{}, p, 1, 1); err == nil {
		t.Fatal("exceeded capacity")
	}
	h.Release()
	invalid := p
	invalid.Levels = []BusLevel{{"music", .2}, {"music", .5}}
	if _, err := s.ApplyMix(scene.NodeHandle{}, invalid, 1, 1); err == nil {
		t.Fatal("ambiguous level")
	}
	for mx.SetBusGain(1, .7) {
	}
	h, err := s.ApplyMix(scene.NodeHandle{}, p, 1, 1)
	if err != nil || s.m.snapshots.pending == 0 {
		t.Fatal("lost pending snapshot", err)
	}
	h.SetWeight(.5)
	mx.Skip(1024)
	s.m.flushMix()
	mx.Skip(48000)
	if s.m.snapshots.pending != 0 || math.Abs(float64(mx.BusGain(4))-.82) > .00001 {
		t.Fatal("stale retry")
	}
	s.close()
	mx.Skip(48000)
	if h.Active() || mx.BusGain(4) != 1 || mx.BusGain(1) != .7 {
		t.Fatal("leaked snapshot or reset settings")
	}
}
