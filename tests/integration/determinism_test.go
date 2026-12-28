package integration

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/animation"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/sdk"
)

func platformerProject(t *testing.T) *project.Project {
	t.Helper()
	p, err := project.Load(copyExample(t, "platformer"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDeterminismPlatformer(t *testing.T) {
	rep, err := run.Determinism(platformerProject(t), run.DeterminismOptions{Frames: 240, Every: 30}, combatModule{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Diverged != 0 {
		t.Fatalf("two runs diverge by frame %d", rep.Diverged)
	}
	for _, id := range []string{"scene", "script.runtime", "physics.sim", animation.ServiceID} {
		if !slices.Contains(rep.Covered, id) {
			t.Fatalf("hash does not cover %s: %v", id, rep.Covered)
		}
	}
}

type wallModule struct{}

type wallClock struct {
	ns int64
}

type wallKey struct {
	ns int64
}

func (k *wallKey) Size() int {
	return 8
}

func (c *wallClock) Capture(reuse rewind.Key) rewind.Key {
	return &wallKey{ns: c.ns}
}

func (c *wallClock) Restore(k rewind.Key) {
	c.ns = k.(*wallKey).ns
}

func (c *wallClock) Hash(h *rewind.Hasher) {
	h.I64(c.ns)
}

type wallTick struct{}

func (wallTick) Run(ctx *engine.Context) {
	if c, ok := engine.ServiceOf[*wallClock](ctx.World, "wall.clock"); ok {
		c.ns = time.Now().UnixNano()
	}
}

func (wallModule) Info() sdk.ModuleInfo {
	return sdk.ModuleInfo{ID: "wall", Version: "0.1.0"}
}

func (wallModule) Register(r *sdk.Registry) error {
	r.System(engine.SystemDesc{ID: "wall.tick", Phase: engine.PhaseUpdate, Scope: engine.ScopePlay, System: wallTick{}})
	return nil
}

func (wallModule) AttachWorld(ctx *sdk.AttachContext) error {
	if ctx.Play && ctx.World != nil {
		ctx.World.SetService("wall.clock", &wallClock{})
	}
	return nil
}

func (wallModule) DetachWorld(ctx *sdk.AttachContext) {
	if ctx.Play && ctx.World != nil {
		ctx.World.RemoveService("wall.clock")
	}
}

func TestDeterminismCatchesWallClock(t *testing.T) {
	rep, err := run.Determinism(platformerProject(t), run.DeterminismOptions{Frames: 60, Every: 10}, combatModule{}, wallModule{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Diverged == 0 || rep.Diverged > 10 {
		t.Fatalf("diverged at %d, want the first checkpoint", rep.Diverged)
	}
}

type transientModule struct {
	wallModule
	runs int
}

func (m *transientModule) Register(r *sdk.Registry) error {
	r.System(engine.SystemDesc{ID: "wall.pulse", Phase: engine.PhaseFixedEnd, Scope: engine.ScopePlay, System: m})
	return nil
}
func (m *transientModule) AttachWorld(ctx *sdk.AttachContext) error {
	if ctx.Play {
		m.runs++
	}
	return m.wallModule.AttachWorld(ctx)
}
func (m *transientModule) Run(ctx *engine.Context) {
	c, ok := engine.ServiceOf[*wallClock](ctx.World, "wall.clock")
	if !ok {
		return
	}
	c.ns = 0
	if ctx.Tick == 137 {
		c.ns = int64(m.runs)
	}
}

func TestDeterminismTransientFixed(t *testing.T) {
	for _, fps := range []int{30, 60, 144} {
		t.Run(fmt.Sprint(fps), func(t *testing.T) {
			rep, err := run.Determinism(platformerProject(t), run.DeterminismOptions{Frames: fps * 3, Every: fps, FrameTime: 1 / float64(fps)}, combatModule{}, new(transientModule))
			if err != nil {
				t.Fatal(err)
			}
			if rep.Tick != 137 || rep.Owner != "wall.clock" || rep.OtherOwner != rep.Owner || !rep.Fixed || rep.Before == rep.After || len(rep.Checkpoints) != 3 {
				t.Fatalf("first difference: %+v", rep)
			}
		})
	}
}

func TestDeterminismEditorAndCLI(t *testing.T) {
	_, pc := rewindSession(t)
	pc.Tick(1.0 / 60)
	w := pc.World()
	h := rewind.NewHasher()
	w.SetService("test.extra", &wallClock{ns: 7})
	w.SetService("test.uncovered", struct{}{})
	w.SetView("test.alias", &wallClock{ns: 7})
	sum, covered, skipped := run.WorldHash(w, h)
	if sum != pc.StateHash() || !slices.Contains(covered, "test.extra") || !slices.Contains(skipped, "test.uncovered") || slices.Contains(covered, "test.alias") {
		t.Fatalf("editor/CLI disagreement: %v, skipped %v", covered, skipped)
	}
	w.RemoveService("test.extra")
	w.SetService("test.renamed", &wallClock{ns: 7})
	if pc.StateHash() == sum {
		t.Fatal("ID substitution not detected")
	}
	w.RemoveService("test.renamed")
	w.SetService("test.extra", &wallClock{ns: 7})
	if pc.StateHash() != sum {
		t.Fatal("registration order changed the digest")
	}
	w.RemoveService("test.uncovered")
	if pc.StateHash() == sum {
		t.Fatal("missing owner was hidden")
	}
}
