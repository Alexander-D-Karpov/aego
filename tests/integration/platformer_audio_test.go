package integration

import (
	"math"
	"testing"

	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/platform"
)

func TestPlatformerMusicDeviceChange(t *testing.T) {
	isolatedReadingProfile(t)
	pf := openPlatformer(t)
	app := pf.app
	pf.step(45)
	w := app.Engine.MainWorld()
	s, m := audio.Of(w), audio.ModuleOf(app.Engine)
	mx := m.Mixer()
	theme := s.CurrentMusic()
	before := m.Spec()
	profile := string(app.Settings.EncodeProfile())
	if theme == 0 || !s.Playing(theme) || mx.BusCount() != 6 {
		t.Fatal(theme, mx.BusCount())
	}
	for i, name := range []string{"master", "music", "sfx", "ui", "ambience", "voice"} {
		idx, ok := mx.Bus(name)
		want := float32(1)
		if i == 1 {
			want = .8
		}
		if !ok || idx != i || m.Volume(name) != want || m.BusVolume(audio.Bus(i)) != 1 || m.BusMuted(audio.Bus(i)) || s.WorldBusGain(audio.Bus(i)) != 1 {
			t.Fatalf("bus %q got index %d, profile %v, session %v, world %v", name, idx, m.Volume(name), m.BusVolume(audio.Bus(i)), s.WorldBusGain(audio.Bus(i)))
		}
	}
	check := func(want float64) {
		t.Helper()
		pos := s.Position(theme)
		pf.step(9)
		pf.noFaults(t)
		got := mx.BusGain(int(audio.BusMusic))
		if math.Abs(float64(got)-want) > 1e-5 || s.CurrentMusic() != theme || !s.Playing(theme) || s.Position(theme) <= pos {
			t.Fatalf("music %v/%v gain %v want %v, position %v to %v", theme, s.CurrentMusic(), got, want, pos, s.Position(theme))
		}
	}
	check(.8)
	m.SetBusVolume(audio.BusMusic, .5)
	check(.4)
	m.SetBusMuted(audio.BusMusic, true)
	check(0)
	for _, spec := range []platform.AudioSpec{{SampleRate: 44100, Channels: 2, Frames: 256}, {SampleRate: 48000, Channels: 2, Frames: 1024}, before} {
		epoch := m.PreviewEpoch()
		if err := m.Reopen(spec); err != nil {
			t.Fatal(err)
		}
		if m.Spec() != spec || mx.SampleRate() != spec.SampleRate || m.PreviewEpoch() <= epoch || m.Mixer() != mx {
			t.Fatal(spec, m.Spec(), mx.SampleRate())
		}
		check(0)
		m.SetBusMuted(audio.BusMusic, false)
		check(.4)
		if m.Stats().Blocks == 0 || m.Stats().Dropped != 0 {
			t.Fatal(spec, m.Stats())
		}
		m.SetBusMuted(audio.BusMusic, true)
	}
	m.SetBusVolume(audio.BusMusic, 1)
	m.SetBusMuted(audio.BusMusic, false)
	check(.8)
	if string(app.Settings.EncodeProfile()) != profile {
		t.Fatal("session or device change modified settings")
	}
	s.StopMusic(0)
	pf.step(4)
	if s.Playing(theme) || s.CurrentMusic() != 0 {
		t.Fatal("music kept playing on replaced output")
	}
}
