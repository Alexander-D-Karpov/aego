package audio

import (
	"math"
	"testing"

	lp "go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/scene"
)

type localFixture struct {
	mode   string
	slots  [2]lp.Seat
	volume float32
}

func (l *localFixture) Players() int                    { return len(l.slots) }
func (l *localFixture) Layout() string                  { return l.mode }
func (l *localFixture) Seat(p int) lp.Seat              { return l.slots[p] }
func (l *localFixture) SessionOwner() int               { return 0 }
func (l *localFixture) Output(int, int, int) mathx.Rect { return mathx.Rect{} }
func (l *localFixture) CueGain(int) float32             { return l.volume }

func stereoFixture(t *testing.T) (*Service, *mix.Mixer, *localFixture, ids.AssetID) {
	t.Helper()
	mx, err := mix.New(mix.Config{SampleRate: 48000, Channels: 2, Voices: 4, Buses: BusDescs()})
	if err != nil {
		t.Fatal(err)
	}
	id := ids.NewAssetID()
	types := scene.NewTypes(schema.NewRegistry())
	if err := schema.RegisterEnum[Bus](types.Schema(), ID+".Bus", enumOf(Buses)...); err != nil {
		t.Fatal(err)
	}
	if err := scene.RegisterComponent[AudioZone2D](types, schema.Name(NameZone)); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	sc := scene.New(types, &previewLifecycleResolver{id: id, raw: privatePreviewArtifact(.25, false)}, scene.Options{})
	w := engine.NewWorld("two")
	l := &localFixture{mode: "vertical", volume: 1}
	for i, x := range []float32{-5, 5} {
		h := sc.Create(sc.Root(), "Player")
		sc.SetPosition(h, mathx.V2(x, 0))
		l.slots[i] = lp.Seat{Status: lp.Ready, Actor: sc.ID(h)}
	}
	sc.Flush()
	sc.UpdateTransforms()
	w.SetView(lp.ServiceID, lp.Session(l))
	s := NewService(&Module{mixer: mx}, sc, w)
	t.Cleanup(s.close)
	return s, mx, l, id
}
func channels(mx *mix.Mixer) (float64, float64) {
	var buf [2048]float32
	mx.Mix(buf[:])
	var left, right float64
	for i := 1024; i < len(buf); i += 2 {
		left += math.Abs(float64(buf[i]))
		right += math.Abs(float64(buf[i+1]))
	}
	return left / 512, right / 512
}

func TestLocalSpatialPCM(t *testing.T) {
	for _, tt := range []struct {
		name, mode  string
		primary     int
		x, listener float32
	}{
		{"left", "joint", -1, -4, -5}, {"right", "joint", -1, 4, 5}, {"equal", "joint", -1, 0, -5}, {"far", "joint", -1, 32, 5}, {"selected", "primary", 1, -4, 5}, {"owner", "primary", -1, 4, -5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, mx, _, clip := stereoFixture(t)
			if !s.ListenLocal(tt.mode, tt.primary) {
				t.Fatal(tt.mode)
			}
			at := mathx.V2(tt.x, 0)
			snd := s.PlayAt(clip, at, Options{Loop: true}, scene.NodeHandle{})
			if snd == 0 || len(s.recs) != 1 {
				t.Fatal("expected one voice")
			}
			voice := s.recs[0]
			g, p := defaultSpatial.At(mathx.V2(tt.listener, 0), at)
			if voice.sentG != g || g != 0 && voice.sentP != p {
				t.Fatal(voice.sentG, g, voice.sentP, p)
			}
			l, r := channels(mx)
			t.Logf("gain %.4f pan %.4f PCM %.6f / %.6f", voice.sentG, voice.sentP, l, r)
			if g == 0 && (l != 0 || r != 0) || g > 0 && (l+r <= 0 || p < 0 && l <= r || p > 0 && r <= l) {
				t.Fatal("gain or pan diverged")
			}
		})
	}
}
func TestListenerRemovalMusicAndPersonalCues(t *testing.T) {
	s, mx, l, id := stereoFixture(t)
	music := s.Music(id, 0)
	s.PlayAt(id, mathx.V2(4, 0), Options{Loop: true}, scene.NodeHandle{})
	ctx := &engine.Context{World: s.world, Unscaled: .01}
	s.update(ctx)
	channels(mx)
	before := s.recs[1].sentG
	s.scene.Destroy(s.scene.Handle(l.slots[1].Actor))
	s.scene.Flush()
	s.update(ctx)
	if x := s.recs[1].sentG; !(x < before && x >= before-.201) {
		t.Fatal("abrupt removal", x, before)
	}
	l.mode = "shared"
	l.slots[1].Status = lp.Free
	if s.PlayFor(id, 1, scene.NodeHandle{}) != 0 {
		t.Fatal("played for empty seat")
	}
	l.slots[1].Status = lp.Ready
	l.volume = .25
	if s.PlayFor(id, 1, scene.NodeHandle{}) == 0 || s.recs[2].sentG != .25 {
		t.Fatal("cue profile")
	}
	s.paused = true
	s.update(ctx)
	if !s.recs[1].held || s.recs[0].held || s.recs[2].held {
		t.Fatal("wrong pause policy")
	}
	channels(mx)
	if !mx.SetBusMute(int(BusMaster), true) {
		t.Fatal("mute")
	}
	channels(mx)
	if a, b := channels(mx); a != 0 || b != 0 {
		t.Fatal("master mute", a, b)
	}
	mx.SetBusMute(int(BusMaster), false)
	s.paused = false
	l.mode = "horizontal"
	s.update(ctx)
	if a, b := channels(mx); a+b == 0 {
		t.Fatal("resume silent")
	}
	if s.CurrentMusic() != music || len(s.recs) != 3 || s.recs[1].held {
		t.Fatal("music restarted or duplicate voice")
	}
}
