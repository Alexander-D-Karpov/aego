package tiles

import (
	"testing"

	lp "go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/scene"
)

type streamingPair struct {
	lp.Session
	pair [2]lp.Seat
}

func (*streamingPair) Players() int         { return 2 }
func (s *streamingPair) Seat(p int) lp.Seat { return s.pair[p] }
func TestStreamingTracksBothSeats(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	r := module.New(types, nil)
	if err := r.Add(New()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Build(); err != nil {
		t.Fatal(err)
	}
	sc := scene.New(types, nil, scene.Options{})
	w := engine.NewWorld("together")
	m := NewLevelManager(w, sc)
	pair := &streamingPair{}
	w.SetView(lp.ServiceID, pair)
	var placements [3]ids.NodeID
	for i, name := range []string{"left", "center", "right"} {
		h := sc.Create(sc.Root(), name)
		placement := scene.Add[SceneInstance](sc, h)
		placement.InstanceID, placement.LoadMode = name, LoadStreamed
		placements[i] = sc.ID(h)
		a := scene.Add[StreamingArea2D](sc, sc.Create(sc.Root(), "trigger"))
		a.LoadMargin = 0
		a.Bounds = mathx.Rect{X: float32(i * 10), Y: -2, W: 9, H: 4}
		a.TargetInstance = name
	}
	for i := range pair.pair {
		h := sc.Create(sc.Root(), "Player")
		sc.SetPosition(h, mathx.V2(float32(2+10*i), 0))
		pair.pair[i] = lp.Seat{Actor: sc.ID(h), Status: lp.Ready}
	}
	check := func(left, center, right bool) {
		t.Helper()
		sc.Flush()
		sc.UpdateTransforms()
		m.stepStreamingAreas(&engine.Context{World: w})
		for i, want := range []bool{left, center, right} {
			if m.wantedPlacements[placements[i]] != want {
				t.Fatalf("region %d want %t, targets %v", i, want, m.targets)
			}
		}
	}
	check(true, true, false)
	sc.SetPosition(sc.Handle(pair.pair[0].Actor), mathx.V2(22, 0))
	check(false, true, true)
	pair.pair[1].Status = lp.Reserved
	check(false, true, true)
	pair.pair[1].Status = lp.Free
	check(false, false, true)
	sc.Destroy(sc.Handle(pair.pair[0].Actor))
	check(false, false, false)
}
