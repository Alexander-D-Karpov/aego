package editor

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/gizmo"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/particles"
	"go.akarpov.ru/aego/scene"
)

type renderSchemaFixture struct{}

func (renderSchemaFixture) Info() module.Info               { return module.Info{ID: "render2d"} }
func (renderSchemaFixture) Register(*module.Registry) error { return nil }

func inspectorFixture(t *testing.T) (*document.SceneDocument, scene.NodeHandle, *schema.TypeDescriptor) {
	t.Helper()
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, renderSchemaFixture{}, particles.New()); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	s := scene.New(types, nil, scene.Options{})
	h := s.Create(s.Root(), "Dust")
	*scene.Add[particles.ParticleSystem2D](s, h) = particles.DefaultParticleSystem2D()
	s.Flush()
	d := document.NewManager(document.Options{Types: types}).New("dust.aescene", s)
	td, _ := types.Schema().ByName(particles.NameSystem)
	return d, h, td
}
func TestShapeHandlesUndoInReflectedSpace(t *testing.T) {
	for _, tc := range []struct {
		part  gizmo.Part
		shape particles.Shape
		field string
		to    mathx.Vec2
	}{{partRadius, particles.Circle, "radius", mathx.V2(3, 4)}, {partDirection, particles.Point, "direction", mathx.V2(-2, 1)}, {partRect, particles.Rect, "rectSize", mathx.V2(2, 3)}, {partEdgeA, particles.Edge, "edgeA", mathx.V2(3, 5)}, {partEdgeB, particles.Edge, "edgeB", mathx.V2(2, 5)}} {
		t.Run(tc.field, func(t *testing.T) {
			d, h, td := inspectorFixture(t)
			s := d.Scene()
			c, _ := scene.Get[particles.ParticleSystem2D](s, h)
			c.Shape = tc.shape
			c.Offset = mathx.V2(.25, .1)
			s.SetLocal(h, scene.Transform2D{Position: mathx.V2(-2, 3), Scale: mathx.V2(-2, 3), Rotation: .3})
			s.UpdateTransforms()
			id := s.ID(h)
			fd, _ := td.Field(tc.field)
			before, _ := s.GetProperty(h, td.ID, fd.ID)
			e := gizmo.NewEdit(s, []ids.NodeID{id}, id, mathx.Vec2{}, gizmo.Snap{})
			e.Tx = d.History.Begin("Move handle")
			g := shapeGizmo{td}
			g.Begin(e, gizmo.Hit{Part: tc.part})
			m := s.World(h)
			for i := 1; i <= 4; i++ {
				e.Mouse = m.Apply(c.Offset.Add(tc.to.Scale(float32(i) / 4)))
				g.Update(e)
			}
			g.End(e)
			e.Tx.Commit()
			if e.Err != nil {
				t.Fatal(e.Err)
			}
			if _, n := d.History.Top(); n != 1 {
				t.Fatalf("drag committed %d steps", n)
			}
			after, _ := s.GetProperty(h, td.ID, fd.ID)
			if after.F == before.F && after.V == before.V {
				t.Fatal("drag did not modify property")
			}
			switch tc.part {
			case partRadius:
				if mathx.Abs(float32(after.F)-5) > 1e-4 {
					t.Fatalf("radius %g", after.F)
				}
			case partRect:
				if after.V.Sub(tc.to.Scale(2)).Len() > 1e-4 {
					t.Fatalf("extent %v", after.V)
				}
			case partEdgeA, partEdgeB:
				if after.V.Sub(tc.to).Len() > 1e-4 {
					t.Fatalf("edge %v", after.V)
				}
			case partDirection:
				if mathx.Abs(float32(after.F)-mathx.Atan2(tc.to.Y, tc.to.X)) > 1e-4 {
					t.Fatalf("angle %g", after.F)
				}
			}
			if err := d.History.Undo(); err != nil {
				t.Fatal(err)
			}
			undo, _ := s.GetProperty(h, td.ID, fd.ID)
			if undo.F != before.F || undo.V != before.V {
				t.Fatal("Undo lost original authoring field")
			}
		})
	}
}
func TestTransportColumns(t *testing.T) {
	for _, tc := range []struct {
		width float32
		cols  int
	}{{52, 1}, {124, 2}, {186, 2}, {260, 4}} {
		if got := transportColumns(tc.width, 58, 4); got != tc.cols {
			t.Fatalf("width %g: got %d columns; want %d", tc.width, got, tc.cols)
		}
	}
}
