package gameplay

import (
	"testing"

	"go.akarpov.ru/aego/contracts/motion2d"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/scene"
)

var _ motion2d.IntentReceiver = (*Service)(nil)

func TestMoveIntent(t *testing.T) {
	types := scene.NewTypes(schema.NewRegistry())
	if err := schema.RegisterEnum[Mode](types.Schema(), "gameplay.MotionMode",
		schema.EnumValue{Name: "platformer", Value: int64(Platformer)},
		schema.EnumValue{Name: "topDown", Value: int64(TopDown)}); err != nil {
		t.Fatal(err)
	}
	if err := schema.RegisterEnum[LeaveMode](types.Schema(), "gameplay.PlatformLeave",
		schema.EnumValue{Name: "keep", Value: int64(LeaveKeep)}); err != nil {
		t.Fatal(err)
	}
	if err := scene.RegisterComponent[Motion2D](types, schema.Name(NameMotion)); err != nil {
		t.Fatal(err)
	}
	s := scene.New(types, nil, scene.Options{})
	node := s.Create(s.Root(), "motion")
	withoutMotion := s.Create(s.Root(), "without motion")
	*scene.Add[Motion2D](s, node) = DefaultMotion()
	s.Flush()
	m, ok := scene.Get[Motion2D](s, node)
	if !ok {
		t.Fatal("motion component is missing")
	}
	svc := NewService(s, nil, nil)

	for _, tc := range []struct {
		name     string
		maxSpeed float32
		velocity mathx.Vec2
		want     mathx.Vec2
	}{
		{"zero", 4, mathx.Vec2{}, mathx.Vec2{}},
		{"partial", 4, mathx.V2(2, -1), mathx.V2(0.5, -0.25)},
		{"maximum", 4, mathx.V2(0, 4), mathx.V2(0, 1)},
		{"clamped", 4, mathx.V2(3, 4), mathx.V2(0.6, 0.8)},
		{"zero speed", 0, mathx.V2(1, 2), mathx.Vec2{}},
		{"threshold speed", 1e-6, mathx.V2(1, 2), mathx.Vec2{}},
		{"negative speed", -1, mathx.V2(1, 2), mathx.Vec2{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m.MaxSpeed = tc.maxSpeed
			if !svc.SetMoveIntent(node, tc.velocity) {
				t.Fatal("motion intent was rejected")
			}
			if !m.st.move.NearlyEqual(tc.want, 1e-6) {
				t.Fatalf("move = %v, want %v", m.st.move, tc.want)
			}
		})
	}

	m.MoveDir(mathx.V2(1, -1))
	m.Velocity = mathx.V2(2, 3)
	if !svc.ClearMoveIntent(node) || m.st.move != (mathx.Vec2{}) {
		t.Fatal("clearing the motion intent failed")
	}
	if m.Velocity != mathx.V2(2, 3) {
		t.Fatal("clearing the intent changed the current velocity")
	}
	if svc.SetMoveIntent(withoutMotion, mathx.V2(1, 0)) || svc.ClearMoveIntent(withoutMotion) {
		t.Fatal("node without a motion component accepted an intent")
	}
}
