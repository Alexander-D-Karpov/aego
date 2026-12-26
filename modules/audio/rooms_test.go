//go:build !aego_runtime

package audio

import (
	"math"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/scene"
)

func TestSplitListenerRoom(t *testing.T) {
	s, _, local, clip := stereoFixture(t)
	var cfg MixSettings
	if err := decodeMixer(ExampleMixer(), &cfg); err != nil {
		t.Fatal(err)
	}
	routes, err := cfg.Buses()
	if err != nil {
		t.Fatal(err)
	}
	mx, err := mix.New(mix.Config{SampleRate: 48000, Channels: 2, Buses: routes})
	if err != nil {
		t.Fatal(err)
	}
	s.m.routes, s.m.mixer = routes, mx
	hall, ok := mx.Bus("hall")
	if !ok || !s.ListenLocal("joint", -1) {
		t.Fatal("split setup")
	}
	h := s.scene.Create(s.scene.Root(), "Room")
	z := scene.Add[AudioZone2D](s.scene, h)
	*z = DefaultZone()
	z.Gain, z.Send, z.Room, z.EdgeWidth, z.Listener = 1, .3, "hall", 1, 1
	z.Area = mathx.Rect{X: 3.5, Y: -2, W: 2, H: 4}
	z.EnterTime, z.ExitTime = .02, .04
	s.scene.Flush()
	z, _ = scene.Get[AudioZone2D](s.scene, h)
	s.scene.UpdateTransforms()
	s.prepareListeners()
	s.updateZones()
	if s.PlayAt(clip, mathx.V2(0, 0), Options{Bus: BusMusic, Loop: true}, scene.NodeHandle{}) == 0 {
		t.Fatal("music source")
	}
	for range 10 {
		channels(mx)
	}
	dry := mx.Stats(int(BusMusic))
	if dry.Voices != 1 || dry.RMS[0] <= 0 || dry.RMS[1] <= 0 || mx.Stats(hall).Peak != [2]float32{} || s.Zone(h).Winner {
		t.Fatal(dry, mx.Stats(hall), s.Zone(h))
	}
	z.Listener = 2
	s.updateZones()
	if v := s.Zone(h); !v.Winner || v.Weight != .5 || v.Send != .15 || v.Fade != .02 || v.Exit != .04 {
		t.Fatal(v)
	}
	for range 18 {
		channels(mx)
	}
	wet := mx.Stats(hall)
	music := mx.Stats(int(BusMusic))
	t.Logf("dry=%v music=%v return=%v", dry, music, wet)
	if wet.RMS[0] <= 0 || wet.RMS[1] <= 0 || music.RMS != dry.RMS || music.Voices != 1 || len(s.recs) != 1 {
		t.Fatal("duplicated voice or missing return")
	}
	for i, sample := range mx.Stats(int(BusMaster)).RMS {
		if !(sample > 0 && sample < dry.RMS[i]*math.Sqrt2) {
			t.Fatal("unexpected energy", i, sample, dry.RMS[i])
		}
	}
	k := s.Capture(nil)
	z.ExitTime = .06
	s.updateZones()
	s.Restore(k)
	if s.exits[BusMusic] != .04 || s.fades[BusMusic] != .02 {
		t.Fatal("lost transition clocks")
	}
	s.prepareListeners()
	z.ExitTime = .04
	s.updateZones()
	if s.exits[BusMusic] != .04 || s.Zone(h).Send != .15 {
		t.Fatal("room state lost on rewind", s.Zone(h))
	}
	ctx := &engine.Context{World: s.world, Unscaled: .005}
	ear := s.scene.Handle(local.slots[1].Actor)
	for i := range 40 {
		s.scene.SetPosition(ear, mathx.V2(5+.001*float32(1-2*(i%2)), 0))
		s.scene.UpdateTransforms()
		s.update(ctx)
		if v := s.Zone(h); !v.Winner || mathx.Abs(v.Send-.15) > .001 {
			t.Fatal("unstable room", v)
		}
	}
	s.scene.Destroy(h)
	s.scene.Flush()
	s.updateZones()
	if s.roomActive != 0 || s.fades[BusMusic] != .04 {
		t.Fatal("zone remained after unload", s.roomActive, s.fades)
	}
}

func TestZoneIdentityRejectsRepeatedFields(t *testing.T) {
	s, _, l, _ := stereoFixture(t)
	id := l.slots[0].Actor.String()
	spawn := aetext.Field{Name: "spawn", Value: aetext.String(id)}
	path := aetext.Field{Name: "path", Value: aetext.String("")}
	if _, ok := zoneIdentity(aetext.Struct(path, spawn)); !ok || !s.scene.IsAlive(s.scene.Handle(l.slots[0].Actor)) {
		t.Fatal("valid spawned reference")
	}
	if _, ok := zoneIdentity(aetext.Struct(spawn, spawn)); ok {
		t.Fatal("two spawn IDs accepted")
	}
}
