package audio

import (
	"math"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"aego/audio/mix"
	"aego/core/mathx"
	"aego/engine"
	"aego/scene"
)

// The same gameplay service drives both a local mixer and the remote consumer used by the audio worker.
func TestMixerLoad(t *testing.T) {
	for _, backend := range []string{"direct", "remote"} {
		t.Run(backend, func(t *testing.T) { runMixerLoad(t, backend == "remote") })
	}
}

func runMixerLoad(t *testing.T, remote bool) {
	const rate, frames = 48000, 512
	var begin, prepared runtime.MemStats
	runtime.ReadMemStats(&begin)
	s, _, _, clip := stereoFixture(t)
	cfg := MixSettings{
		Children: []ChildBus{{ID: "hall", Parent: "ambience"}, {ID: "chamber", Parent: "ambience"}},
		Sends:    []SendRoute{{From: "sfx", To: "hall", Room: "hall"}, {From: "sfx", To: "chamber", Room: "small", Gain: .08}},
		Ducks:    []DuckRule{{Target: "music", Ducking: mix.Ducking{Source: "voice", Gain: .4, Attack: .03, Hold: .12, Release: .35}}},
	}
	routes, err := cfg.Buses()
	if err != nil {
		t.Fatal(err)
	}
	spec := mix.Config{SampleRate: rate, Channels: 2, Block: frames, Voices: 64, Buses: routes}
	mx, err := mix.New(spec)
	if err != nil {
		t.Fatal(err)
	}
	s.m.routes, s.m.mixer = routes, mx
	var client *mix.RemoteClient
	var consumer *mix.RemoteMixer
	if remote {
		if client, err = mix.NewRemoteClient(mx); err != nil {
			t.Fatal(err)
		}
		if consumer, err = mix.NewRemoteMixer(spec); err != nil {
			t.Fatal(err)
		}
	}
	var active scene.NodeHandle
	for i, room := range []string{"chamber", "hall"} {
		active = s.scene.Create(s.scene.Root(), room)
		z := scene.Add[AudioZone2D](s.scene, active)
		*z = DefaultZone()
		z.Area = mathx.Rect{X: -7, Y: -3, W: 14, H: 6}
		z.Listener, z.Priority, z.Bus = int32(i+1), int32(i), BusSfx
		z.Room, z.Send, z.Gain, z.EdgeWidth = room, .3, .85, 1
	}
	s.scene.Flush()
	s.scene.UpdateTransforms()
	if !s.ListenLocal("joint", -1) {
		t.Fatal("two listener setup failed")
	}
	ctx := &engine.Context{World: s.world, Unscaled: float64(frames) / rate}
	s.update(ctx)
	if v := s.Zone(active); !v.Winner || v.Competing != 2 || v.Send != .3 || s.local.active != 3 {
		t.Fatal("missing room or seat", v, s.local)
	}
	for i := range 32 {
		at := mathx.V2(float32(i%16)-7.5, float32(i/16)*2-1)
		s.PlayAt(clip, at, Options{Volume: .018, Pitch: 1 + float32(i%4)*.06, Loop: true, Bus: BusSfx}, scene.NodeHandle{})
	}
	for i := range 5 {
		bus := BusMusic
		if i == 4 {
			bus = BusVoice
		}
		s.Play(clip, Options{Volume: .05, Bus: bus, Loop: true}, scene.NodeHandle{})
	}
	var pcm [frames * 2]float32
	render := func() {
		if consumer == nil {
			mx.Mix(pcm[:])
			return
		}
		if err := consumer.Mix(pcm[:]); err != nil {
			t.Fatal(err)
		}
	}
	sync := func() {
		if client == nil {
			return
		}
		for {
			cmd, ok, err := client.Next()
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				break
			}
			if err := consumer.Accept(cmd); err != nil {
				t.Fatal(err)
			}
		}
	}
	ack := func() {
		if consumer == nil {
			return
		}
		b, err := consumer.Drain()
		if err != nil {
			t.Fatal(err)
		}
		if err := client.Apply(b); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	render()
	ack()
	if mx.Active() != 37 || len(s.recs) != 37 {
		t.Fatal("expected 32 spatial sources, 4 music layers and voice", mx.Active())
	}
	runtime.ReadMemStats(&prepared)
	t.Logf("os=%s arch=%s go=%s heap_delta=%d B", runtime.GOOS, runtime.GOARCH, runtime.Version(), int64(prepared.HeapAlloc)-int64(begin.HeapAlloc))
	for range 120 {
		render()
	}
	ack()
	if n := testing.AllocsPerRun(50, render); n != 0 {
		t.Fatalf("steady-state audio callback %.1f allocs", n)
	}
	ack()
	if mx.Stats(int(BusVoice)).RMS[0] <= 0 || mx.Stats(int(BusMusic)).Voices != 4 || mx.Stats(int(BusSfx)).Voices != 32 || mx.Stats(int(BusMaster)).Overload || math.IsNaN(float64(pcm[0])) {
		t.Fatal("invalid mix", mx.Stats(0), mx.Stats(1), mx.Stats(2), mx.Stats(5))
	}
	if os.Getenv("AEGO_MIXER_MEASURE") != "1" {
		return
	}
	const window = time.Second * frames / rate
	var samples [600]time.Duration
	for run := range 3 {
		late := 0
		var sum time.Duration
		for i := range samples {
			s.update(ctx)
			sync()
			start := time.Now()
			render()
			d := time.Since(start)
			samples[i] = d
			sum += d
			if d >= window {
				late++
			}
			ack()
		}
		slices.Sort(samples[:])
		t.Logf("run=%d blocks=600 samples=512 rate=48000 voices=%d p50=%v p95=%v p99=%v max=%v slack=%v mean_window_pct=%.3f over_window=%d dropped=%d", run+1, mx.Active(), samples[299], samples[569], samples[593], samples[599], window-samples[593], 100*float64(sum)/float64(time.Duration(len(samples))*window), late, mx.Commands().Dropped())
		if samples[593] >= window || mx.Commands().Dropped() != 0 || mx.Active() != 37 {
			t.Error("audio budget or voice count")
		}
	}
}
