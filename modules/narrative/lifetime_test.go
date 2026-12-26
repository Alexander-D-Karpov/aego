package narrative

import (
	"context"
	"io"
	"runtime"
	"testing"
	"time"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/scene"
)

func TestIdleStoryNoAllocations(t *testing.T) {
	d, err := dialogue.Parse([]byte(`dialogue version=1 {
  entry id="call" {name="start" next={id="incoming" to="report"}}
  line id="report" {text="radio.hail" next={id="confirm" to="done"}}
  end id="done" {result="sent"}
 }`), "drone")
	if err != nil {
		t.Fatal(err)
	}
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), radioFixture{bytes: d.Binary()}, scene.Options{})
	ownerID := ids.NodeID{Lo: 3}
	owner := sc.CreateWithID(sc.Root(), "drone", ownerID)
	sc.Flush()
	world := engine.NewWorld("radio")
	s := &Service{sc: sc, world: world, module: New()}
	world.SetService(ServiceID, s)
	ctx := &engine.Context{World: world, Dt: 1.0 / 60}
	frame := func() {
		stepSystem{}.Run(ctx)
		displaySystem{}.Run(ctx)
		presentSystem{}.Run(ctx)
	}
	measure := func(label string) {
		t.Helper()
		n := testing.AllocsPerRun(600, frame)
		t.Logf("%s 600 frames %.3f allocations/frame", label, n)
		if n != 0 || s.movies.count != 0 || len(s.sounding) != 0 {
			t.Fatalf("unnecessary work while %s", label)
		}
	}
	measure("idle")
	id := ids.AssetID{Lo: 1}
	if _, err := s.Start(owner, id, "start", 0); err != nil {
		t.Fatal(err)
	}
	measure("waiting on a line")
	if s.sessions[0].run == nil || s.sessions[0].run.Phase() != dialogue.Line {
		t.Fatal("did not retain a visible line")
	}
}

type openGate struct {
	entered, closed chan struct{}
	wait            bool
}

func (g *openGate) Close() error { close(g.closed); return nil }

// A late resource must still close when a storage backend finishes after cancellation.
func (g *openGate) open(ctx context.Context, clip *matroska.Clip) (*matroska.Clip, io.Closer, error) {
	close(g.entered)
	if g.wait {
		<-ctx.Done()
	}
	return clip, g, nil
}

func TestSequencePendingLifetime(t *testing.T) {
	s, a, h, _ := videoWorld(t)
	reel := s.sc.Resolver().(*testReel)
	movie := ids.NewAssetID()
	present := func() { presentSystem{}.Run(&engine.Context{World: s.world}) }
	base := runtime.NumGoroutine()
	idle := func() {
		p := s.Profile()
		if len(p.Dialogues)+len(p.Videos)+len(p.Sequences)+len(s.sounding)+s.movies.count != 0 || a.live || a.overlap {
			t.Fatal("retained presentation", p, a.live, a.overlap)
		}
		if img, _ := s.VideoFrame(h, "Feed"); img != nil {
			t.Fatal("stale picture")
		}
	}
	opened := func(wait bool) {
		gate := &openGate{make(chan struct{}), make(chan struct{}), wait}
		reel.gate = gate
		present()
		select {
		case <-gate.entered:
		case <-time.After(time.Second):
			t.Fatal("video open did not start")
		}
	}
	drained := func() {
		select {
		case <-reel.gate.closed:
		case <-time.After(time.Second):
			t.Fatal("stream not closed")
		}
	}
	start := func() int64 {
		id, err := s.PlaySequence(h, movie, "gate", "1", []Binding{{Role: "Panel", Target: h}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	for cycle := range 100 {
		if cycle > 0 {
			h = s.sc.Create(s.sc.Root(), "root")
			scene.Add[screenProbe](s.sc, h)
			s.sc.Flush()
		}
		id := start()
		opened(true)
		saved := saveMovie(t, s)
		if !s.ControlSequence(h, id, 0, "skip", "") {
			t.Fatal("skip", cycle)
		}
		s.stepSequences(1.0 / 60)
		present()
		drained()
		idle()
		if err := loadMovie(s, saved); err != nil {
			t.Fatal("load", cycle, err)
		}
		opened(false)
		waitPicture(t, s, h, 0)
		if !a.live {
			t.Fatal("no restored audio", cycle)
		}
		if !s.ControlSequence(h, id, 0, "cancel", "") {
			t.Fatal("cancel", cycle)
		}
		s.stepSequences(1.0 / 60)
		present()
		drained()
		idle()

		id = start()
		opened(true)
		if err := loadMovie(s, saved); err != nil {
			t.Fatal("reload", cycle, err)
		}
		drained()
		if s.ControlSequence(h, id, 0, "skip", "") {
			t.Fatal("stale handle", cycle)
		}
		opened(true)
		s.sc.Destroy(h)
		s.sc.Flush()
		s.stepSequences(1.0 / 60)
		present()
		drained()
		idle()
		for i := range s.director.slots {
			if s.director.slots[i].run != nil {
				t.Fatal("unloaded owner retained", cycle)
			}
		}
	}
	until := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > base && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > base {
		t.Fatalf("goroutines %d -> %d", base, n)
	}
	if a.id != 100 {
		t.Fatal("restored voices", a.id)
	}
	t.Logf("cycles=100 streams_closed=400 voices_stopped=%d goroutines=%d->%d", a.id, base, runtime.NumGoroutine())
}
