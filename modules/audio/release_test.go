package audio

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/scene"
)

func TestDetachUnderPressure(t *testing.T) {
	for _, tc := range []string{"detach", "discard-portal", "seek", "stop-then-detach"} {
		t.Run(tc, func(t *testing.T) {
			s, mx, _, clip := stereoFixture(t)
			h := s.scene.Create(s.scene.Root(), "Hall")
			z := scene.Add[AudioZone2D](s.scene, h)
			*z = DefaultZone()
			z.Area = mathx.Rect{X: -10, Y: -10, W: 20, H: 20}
			z.FadeTime = .01
			s.scene.Flush()
			s.scene.UpdateTransforms()
			s.updateZones()
			id := s.Music(clip, 0)
			mx.Skip(4800)
			if !mx.Live(id.voice()) || mx.BusGain(int(BusMusic)) != .5 {
				t.Fatal("loop setup", id, mx.BusGain(int(BusMusic)), s.Zone(h))
			}
			k := s.Capture(nil)
			for mx.SetBusGain(int(BusSfx), 1) {
			}
			switch tc {
			case "discard-portal":
				transfer := s.HoldPortalMusic()
				s.close()
				transfer(nil)
			case "seek":
				s.Restore(k)
			case "stop-then-detach":
				s.Stop(id, 0)
				s.close()
			default:
				s.close()
			}
			if mx.Commands().Dropped() == 0 {
				t.Fatal("expected queue pressure")
			}
			for range 5 {
				mx.Mix(make([]float32, 4096))
				s.m.update(0)
			}
			if mx.Live(id.voice()) || mx.Active() != 0 {
				t.Error("orphan loop after owner release")
			}
			if tc != "seek" && mx.BusGain(int(BusMusic)) != 1 {
				t.Error("orphan world gain", mx.BusGain(int(BusMusic)))
			}
		})
	}
}

func TestDetachBeforeNewZone(t *testing.T) {
	s, mx, _, _ := stereoFixture(t)
	s.worldG[BusMusic] = .5
	mx.SetBusLayer(int(BusMusic), mix.LayerWorld, .5, 0)
	for mx.SetBusGain(int(BusSfx), 1) {
	}
	s.close()
	mx.Skip(4800)
	next := NewService(s.m, s.scene, s.world)
	h := s.scene.Create(s.scene.Root(), "New room")
	z := scene.Add[AudioZone2D](s.scene, h)
	*z = DefaultZone()
	z.Gain, z.FadeTime = .25, .01
	s.scene.Flush()
	s.scene.UpdateTransforms()
	next.updateZones()
	s.m.update(0)
	mx.Skip(4800)
	if mx.BusGain(int(BusMusic)) != .25 {
		t.Fatal("old world reset overwrote incoming mix", mx.BusGain(int(BusMusic)), next.Zone(h))
	}
	next.close()
}

func TestDetachWhileWorkerAcknowledgementPending(t *testing.T) {
	s, mx, _, clip := stereoFixture(t)
	c, err := mix.NewRemoteClient(mx)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := mix.NewRemoteMixer(mix.Config{SampleRate: 48000, Channels: 2, Voices: 4, Buses: BusDescs()})
	if err != nil {
		t.Fatal(err)
	}
	transfer := func() {
		t.Helper()
		for {
			cmd, ok, err := c.Next()
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				return
			}
			if err := remote.Accept(cmd); err != nil {
				t.Fatal(err)
			}
		}
	}
	drain := func() {
		t.Helper()
		if err := remote.Mix(make([]float32, 9600)); err != nil {
			t.Fatal(err)
		}
		b, err := remote.Drain()
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Apply(b); err != nil {
			t.Fatal(err)
		}
	}
	id := s.Music(clip, 0)
	for mx.SetBusGain(int(BusSfx), 1) {
	}
	transfer()
	s.close()
	if len(s.m.releases) != 1 || mx.Commands().Len() != 0 {
		t.Fatal("in-flight commands did not retain their queue slots")
	}
	s.m.update(0)
	drain()
	if !mx.Live(id.voice()) {
		t.Fatal("released before worker applied stop")
	}
	s.m.update(0)
	transfer()
	drain()
	if len(s.m.releases) != 0 || mx.Live(id.voice()) || mx.Active() != 0 {
		t.Fatal("stale release after remote drain")
	}
}
