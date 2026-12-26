//go:build aego_editor

package docsview

import (
	"encoding/json"
	"math"
	"testing"

	"go.akarpov.ru/aego/app/playground"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/physics"
	"go.akarpov.ru/aego/modules/physics/components"
	"go.akarpov.ru/aego/scene"
)

func TestRevoluteTryRotatesRealJointAndResets(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	e, ok := p.Docs().Get("physics.RevoluteJoint2D")
	if !ok || e.Demo == nil {
		t.Fatal("Revolute Joint component contract is absent")
	}
	code, err := p.TryCode(e.TryScript)
	if err != nil {
		t.Fatal(err)
	}
	a := newHeadless(t)
	req, err := json.Marshal(map[string]any{"code": code, "scene": e.Try, "select": e.TrySelect, "prefabs": e.TryPrefabs, "artifacts": e.TryArtifacts})
	if err != nil {
		t.Fatal(err)
	}
	if r := a.Call("load", req); r.Error != "" {
		t.Fatal(r.Error)
	}
	advance := func(frames int) {
		t.Helper()
		// The first frame also publishes pending document edits into a fresh world.
		a.session.Tick(1.0 / 60)
		for i := 0; i <= frames && a.session.Controller().World().Time.Tick() < uint64(frames); i++ {
			a.session.Tick(1.0 / 60)
		}
		if got := a.session.Controller().World().Time.Tick(); got != uint64(frames) {
			t.Fatalf("expected fixed tick %d, reached %d", frames, got)
		}
	}
	advance(10)
	state := func() (*components.RevoluteJoint2D, float32, mathx.Vec2) {
		t.Helper()
		sc := a.session.Controller().Scene()
		arm := sc.Find(sc.Root(), "Arm")
		joint, ok := scene.Get[components.RevoluteJoint2D](sc, arm)
		if !ok {
			t.Fatal("revolute joint is absent")
		}
		sim := physics.SimOf(a.session.Controller().World())
		if sim == nil || sim.Stats().Joints != 1 {
			t.Fatal("the physics world did not create the joint")
		}
		return joint, sc.Local(arm).Rotation, sc.World(arm).Apply(joint.Anchor)
	}
	joint, angle, pivot := state()
	if !joint.EnableMotor || joint.Speed != 2 || angle >= -0.01 {
		t.Fatalf("default motor did not turn the arm: speed=%v angle=%v", joint.Speed, angle)
	}
	if r := a.Call("set", []byte(`{"component":"physics.RevoluteJoint2D","field":"Speed","value":6}`)); r.Error != "" {
		t.Fatal(r.Error)
	}
	advance(30)
	joint, rotated, rotatedPivot := state()
	if joint.Speed != 6 || math.Abs(float64(rotated)) < 0.5 || rotatedPivot.Sub(pivot).Len() > 0.15 {
		t.Fatalf("the real joint motor did not rotate around its pivot: speed=%v angle=%v pivot=%v -> %v", joint.Speed, rotated, pivot, rotatedPivot)
	}
	if r := a.Call("reset", nil); r.Error != "" {
		t.Fatal(r.Error)
	}
	advance(10)
	joint, restored, restoredPivot := state()
	if joint.Speed != 2 || math.Abs(float64(restored-angle)) > 0.001 || restoredPivot.Sub(pivot).Len() > 0.01 {
		t.Fatalf("Reset did not restore the default motor and arm angle: speed=%v angle=%v pivot=%v", joint.Speed, restored, restoredPivot)
	}
	if messages := errorsOf(a); len(messages) != 0 {
		t.Fatalf("Revolute Joint Try runtime errors: %v", messages)
	}
}
