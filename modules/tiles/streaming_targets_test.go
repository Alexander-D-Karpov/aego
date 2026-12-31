package tiles

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/scene"
)

func streamingScene(tb testing.TB, nodes int) (*scene.Scene, *LevelManager, *engine.Context) {
	tb.Helper()
	types, err := base.NewTypes()
	if err != nil {
		tb.Fatal(err)
	}
	r := module.New(types, nil)
	for _, mod := range []module.Module{base.Core{}, New()} {
		if err := r.Add(mod); err != nil {
			tb.Fatal(err)
		}
	}
	if _, err := r.Build(); err != nil {
		tb.Fatal(err)
	}
	sc := scene.New(types, nil, scene.Options{})
	w := engine.NewWorld("streaming")
	m := NewLevelManager(w, sc)
	place := sc.Create(sc.Root(), "level")
	p := scene.Add[SceneInstance](sc, place)
	p.InstanceID, p.LoadMode = "level", LoadStreamed
	a := scene.Add[StreamingArea2D](sc, sc.Create(sc.Root(), "area"))
	a.Bounds, a.TargetInstance = mathx.Rect{X: -1, Y: -1, W: 2, H: 2}, "level"
	for i := range nodes {
		sc.SetPosition(sc.Create(sc.Root(), "n"+strconv.Itoa(i)), mathx.V2(float32(i), 50))
	}
	player := sc.Create(sc.Root(), "Player")
	if !sc.AddTag(player, "Player") {
		tb.Fatal("the scene has no tags component")
	}
	sc.Flush()
	sc.UpdateTransforms()
	return sc, m, &engine.Context{World: w}
}

// targetsByFullScan asks every node for both tags.
func targetsByFullScan(sc *scene.Scene) []mathx.Vec2 {
	var out []mathx.Vec2
	for _, node := range sc.PreOrder() {
		if sc.EffectiveEnabled(node) && (sc.Name(node) == "Player" || sc.HasTag(node, "Player") || sc.HasTag(node, "StreamTarget")) {
			out = append(out, sc.WorldPosition(node))
		}
	}
	return out
}

// Two scenes get the same changes, because collecting targets can itself refresh the enabled flags.
func TestStreamingTargetsMatchAFullScan(t *testing.T) {
	for _, limit := range []int{12, 60} {
		r := rand.New(rand.NewPCG(3, uint64(limit)))
		sc, m, ctx := streamingScene(t, 0)
		twin, _, _ := streamingScene(t, 0)
		both := func(fn func(*scene.Scene)) { fn(sc); fn(twin) }
		area := sc.Handle(m.areaID(t))
		var live []scene.NodeHandle
		found, x := 0, 100
		for step := range 6000 {
			var h scene.NodeHandle
			if len(live) > 0 {
				h = live[r.IntN(len(live))]
			}
			pick, coin := r.IntN(4), r.IntN(3) > 0
			switch op := r.IntN(9); {
			case op < 2 || len(live) == 0:
				parent := sc.Root()
				if len(live) > 0 && coin && sc.IsAlive(h) {
					parent = h
				}
				x += 3
				both(func(s *scene.Scene) {
					h = s.Create(parent, []string{"Player", "crate", "drone", "wall"}[pick])
					s.SetPosition(h, mathx.V2(float32(x), 0))
				})
				live = append(live, h)
			case op == 2:
				both(func(s *scene.Scene) {
					s.AddTag(h, []string{"Player", "StreamTarget", "StreamTarget.boss", "Enemy"}[pick])
				})
			case op == 3:
				both(func(s *scene.Scene) { s.RemoveTag(h, []string{"Player", "StreamTarget"}[pick%2]) })
			case op == 4:
				both(func(s *scene.Scene) { s.SetEnabled(h, coin) })
			case op == 5:
				both(func(s *scene.Scene) { s.Destroy(h) })
			case op == 6:
				both(func(s *scene.Scene) { s.SetPosition(h, mathx.V2(float32(x+pick), 1)) })
			default:
				both(func(s *scene.Scene) {
					s.Flush()
					if coin {
						s.UpdateTransforms()
					}
				})
				live = slices.DeleteFunc(live, func(h scene.NodeHandle) bool { return !sc.IsAlive(h) })
				if len(live) > limit {
					both(func(s *scene.Scene) { s.Destroy(live[0]) })
				}
			}
			if r.IntN(3) > 0 {
				continue
			}
			want := targetsByFullScan(twin)
			twin.World(area)
			m.stepStreamingAreas(ctx)
			if !slices.Equal(m.targets, want) {
				t.Fatalf("limit %d, step %d: targets %v, a full scan finds %v", limit, step, m.targets, want)
			}
			found = max(found, len(want))
		}
		if limit > 16 && found <= 16 {
			t.Fatalf("at most %d targets, the case with many of them was not reached", found)
		}
	}
}

func (m *LevelManager) areaID(tb testing.TB) (id ids.NodeID) {
	tb.Helper()
	scene.Query1[StreamingArea2D](m.scene).Each(func(h scene.NodeHandle, _ *StreamingArea2D) { id = m.scene.ID(h) })
	return id
}

func BenchmarkStreamingAreas(b *testing.B) {
	_, m, ctx := streamingScene(b, 5000)
	b.ReportAllocs()
	for b.Loop() {
		m.stepStreamingAreas(ctx)
	}
}
