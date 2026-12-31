package systems_test

import (
	"math/rand/v2"
	"testing"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/physics"
	"go.akarpov.ru/aego/modules/physics/components"
	"go.akarpov.ru/aego/modules/physics/systems"
	"go.akarpov.ru/aego/modules/physics/world"
	"go.akarpov.ru/aego/scene"
)

type rig struct {
	s   *scene.Scene
	sim *systems.Sim
}

func newRig(tb testing.TB) *rig {
	tb.Helper()
	types := scene.NewTypes(schema.NewRegistry())
	if _, err := module.Load(types, nil, physics.New()); err != nil {
		tb.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		tb.Fatal(err)
	}
	s := scene.New(types, nil, scene.Options{})
	var layers [32]uint32
	for i := range layers {
		layers[i] = ^uint32(0)
	}
	sim, err := systems.New(s, world.DefaultConfig(), layers, log.Nop())
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(sim.Close)
	return &rig{s: s, sim: sim}
}

func (r *rig) collider(parent scene.NodeHandle, at mathx.Vec2, typ components.BodyType, body, circle bool) scene.NodeHandle {
	h := r.s.Create(parent, "body")
	r.s.SetPosition(h, at)
	if body {
		b := scene.Add[components.Body2D](r.s, h)
		*b = components.DefaultBody2D()
		b.Type = typ
	}
	if circle {
		c := scene.Add[components.CircleCollider2D](r.s, h)
		*c = components.DefaultCircle()
		return h
	}
	c := scene.Add[components.BoxCollider2D](r.s, h)
	*c = components.DefaultBox()
	return h
}

func (r *rig) step() {
	r.s.Flush()
	r.sim.Sync()
	r.sim.Step(1.0 / 60)
	r.sim.Writeback()
}

func (r *rig) hash() [32]byte {
	h := rewind.NewHasher()
	r.sim.Hash(h)
	r.s.UpdateTransforms()
	return h.Sum()
}

func TestSyncSkipsOnlyCollidersThatDidNotMove(t *testing.T) {
	type snapshot struct{ scene, sim [2]rewind.Key }
	for seed := range uint64(6) {
		r := rand.New(rand.NewPCG(seed, 5))
		twins := [2]*rig{newRig(t), newRig(t)}
		both := func(fn func(*rig)) { fn(twins[0]); fn(twins[1]) }
		both(func(g *rig) {
			h := g.collider(g.s.Root(), mathx.V2(0, 6), components.Static, false, false)
			g.s.SetScale(h, mathx.V2(30, 1))
		})
		var live []scene.NodeHandle
		var saved *snapshot
		for tick := range 700 {
			var h scene.NodeHandle
			if len(live) > 0 {
				h = live[r.IntN(len(live))]
			}
			x, y, kind, coin := r.Float32()*12-6, r.Float32()*8-4, components.BodyType(r.IntN(3)), r.IntN(2) == 0
			switch op := r.IntN(24); {
			case op < 3 && len(live) < 25:
				circle, body := r.IntN(2) == 0, r.IntN(4) > 0
				both(func(g *rig) {
					parent := g.s.Root()
					if coin && !h.IsZero() && g.s.IsAlive(h) {
						parent = h
					}
					n := g.collider(parent, mathx.V2(x, y), kind, body, circle)
					if g == twins[1] {
						live = append(live, n)
					}
				})
			case h.IsZero():
			case op == 3:
				both(func(g *rig) { g.s.SetPosition(h, mathx.V2(x, y)) })
			case op == 4:
				both(func(g *rig) { g.s.SetRotation(h, x) })
			case op == 5:
				both(func(g *rig) { g.s.SetScale(h, mathx.V2(1+mathx.Abs(x)/6, 1+mathx.Abs(y)/4)) })
			case op == 6:
				both(func(g *rig) { g.s.SetEnabled(h, coin) })
			case op == 7:
				both(func(g *rig) {
					if c, ok := scene.Get[components.BoxCollider2D](g.s, h); ok {
						c.Size.X = 0.5 + mathx.Abs(x)/6
					}
				})
			case op == 8 && len(live) > 8:
				both(func(g *rig) { g.s.Destroy(h) })
			case op == 9:
				other := live[r.IntN(len(live))]
				both(func(g *rig) { g.s.Reparent(h, other, -1) })
			case op == 12:
				both(func(g *rig) {
					if b, ok := scene.Get[components.Body2D](g.s, h); ok {
						b.Type = kind
					}
				})
			case op == 10:
				saved = &snapshot{}
				for i, g := range twins {
					g.s.Flush()
					saved.scene[i], saved.sim[i] = g.s.Capture(nil), g.sim.Capture(nil)
				}
			case op == 11 && saved != nil:
				for i, g := range twins {
					g.s.Restore(saved.scene[i])
					g.sim.Restore(saved.sim[i])
				}
			}
			twins[1].sim.ForgetPoses()
			both((*rig).step)
			alive := live[:0]
			for _, n := range live {
				if twins[0].s.IsAlive(n) {
					alive = append(alive, n)
				}
			}
			live = alive
			if saved != nil && r.IntN(60) == 0 {
				saved = nil
			}
			if twins[0].hash() != twins[1].hash() {
				t.Fatalf("seed %d, tick %d: the simulation differs from one that works out every pose", seed, tick)
			}
		}
	}
}

// The body moves under a collider that keeps its place in the world.
func TestSyncFollowsTheBodyUnderAStillCollider(t *testing.T) {
	var hashes [2][32]byte
	for i, forget := range []bool{false, true} {
		r := newRig(t)
		body := r.collider(r.s.Root(), mathx.V2(0, 0), components.Kinematic, true, false)
		arm := r.collider(body, mathx.V2(4, 0), components.Static, false, false)
		r.step()
		r.s.SetPosition(body, mathx.V2(1, 0))
		r.s.SetPosition(arm, mathx.V2(3, 0))
		if forget {
			r.sim.ForgetPoses()
		}
		r.step()
		hashes[i] = r.hash()
	}
	if hashes[0] != hashes[1] {
		t.Fatal("the collider kept its old place on the body")
	}
}

func BenchmarkSyncAtRest(b *testing.B) {
	r := newRig(b)
	for i := range 2000 {
		r.collider(r.s.Root(), mathx.V2(float32(i%50)*3, float32(i/50)*3), components.Static, i%2 == 0, i%3 == 0)
	}
	r.step()
	b.ReportAllocs()
	for b.Loop() {
		r.sim.Sync()
	}
}
