package scene

import (
	"math/rand/v2"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rewind"
)

// A pose read used to update the whole scene. Both scenes get the same edits; full keeps doing that, lazy resolves only what it needs.
func TestWorldReadMatchesFullUpdate(t *testing.T) {
	const flags = flagAlive | flagEnabled | flagEffective | flagPendingDestroy | flagUnder3D
	for seed := range uint64(150) {
		r := rand.New(rand.NewPCG(seed, 2))
		lazy, full := New(newTypes(t), nil, Options{}), New(newTypes(t), nil, Options{})
		live := []NodeHandle{lazy.Root()}
		pick := func() NodeHandle { return live[r.IntN(len(live))] }
		both := func(edit func(*Scene)) { edit(lazy); edit(full) }
		read := func(h NodeHandle) {
			if n, ok := full.nodes.Get(h); ok && n.has(flagWorldDirty) {
				full.UpdateTransforms()
			}
		}
		var id uint64
		var lazyKey, fullKey rewind.Key
		for step := range 1500 {
			switch h, k := pick(), r.IntN(20); {
			case k < 3:
				sp := Space(r.IntN(2))
				if !lazy.AllowsSpace(h, sp) || !lazy.IsAlive(h) {
					sp = Space2D
				}
				id++
				both(func(s *Scene) {
					if c, err := s.CreateIn(h, "n", ids.NodeID{Lo: id}, sp); err == nil && s == lazy {
						live = append(live, c)
					}
				})
			case k < 7:
				p, a := mathx.Vec2{X: r.Float32() * 10, Y: r.Float32() * 10}, r.Float32()
				both(func(s *Scene) {
					s.SetPosition(h, p)
					s.SetRotation(h, a)
					s.SetPosition3D(h, mathx.Vec3{X: p.X, Y: p.Y, Z: a})
				})
			case k < 8:
				on := r.IntN(3) > 0
				both(func(s *Scene) { s.SetEnabled(h, on) })
			case k < 9:
				to := pick()
				both(func(s *Scene) { _ = s.Reparent(h, to, -1) })
			case k < 10 && r.IntN(3) == 0:
				both(func(s *Scene) { s.Destroy(h) })
			case k < 11:
				at := Transform2D{Position: mathx.Vec2{X: r.Float32()}, Scale: mathx.Vec2{X: 1, Y: 1}}
				both(func(s *Scene) { s.SetPresentationLocal(h, at) })
			case k < 12 && r.IntN(4) == 0:
				both(func(s *Scene) { s.ClearPresentation() })
			case k < 13:
				both(func(s *Scene) { s.Flush() })
			case k < 14:
				both(func(s *Scene) { s.UpdateTransforms() })
			case k < 15 && r.IntN(3) == 0:
				both(func(s *Scene) { s.Flush() })
				lazyKey, fullKey = lazy.Capture(nil), full.Capture(nil)
			case k < 15 && lazyKey != nil && r.IntN(3) == 0:
				lazy.Restore(lazyKey)
				full.Restore(fullKey)
			case k < 16:
				if a, b := lazy.RenderWorld(h), full.RenderWorld(h); a != b {
					t.Fatalf("seed %d step %d: render pose %v, want %v", seed, step, a, b)
				}
			case k < 17:
				read(h)
				if a, b := lazy.World4(h), full.World4(h); a != b {
					t.Fatalf("seed %d step %d: 3D pose %v, want %v", seed, step, a, b)
				}
			case k < 18:
				if n, ok := full.nodes.Get(h); ok && n.space == Space2D {
					read(h)
				}
				if a, b := lazy.Under3D(h), full.Under3D(h); a != b {
					t.Fatalf("seed %d step %d: under 3D %v, want %v", seed, step, a, b)
				}
			default:
				read(h)
				if a, b := lazy.World(h), full.World(h); a != b {
					t.Fatalf("seed %d step %d: pose %v, want %v", seed, step, a, b)
				}
			}
			if lazy.orderDirty != full.orderDirty || lazy.presDirty != full.presDirty {
				t.Fatalf("seed %d step %d: pending order %v or presentation %v, want %v and %v", seed, step, lazy.orderDirty, lazy.presDirty, full.orderDirty, full.presDirty)
			}
			for _, h := range live {
				a, aok := lazy.nodes.Get(h)
				b, bok := full.nodes.Get(h)
				if aok != bok || aok && a.flags&flags != b.flags&flags {
					t.Fatalf("seed %d step %d: node %v flags differ", seed, step, h)
				}
			}
		}
	}
}

func TestWorldReadDoesNotAllocate(t *testing.T) {
	s := newScene(t)
	parent := s.Create(s.Root(), "Parent")
	child := s.Create(parent, "Child")
	s.Flush()
	s.UpdateTransforms()
	if n := testing.AllocsPerRun(100, func() {
		s.SetPosition(parent, s.WorldPosition(child).Add(mathx.Vec2{X: 1}))
	}); n != 0 {
		t.Fatalf("reading a moved node allocates %v times", n)
	}
}
