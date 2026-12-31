package scene

import (
	"strconv"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
)

func buildScene(b *testing.B, parents, children int) (*Scene, []NodeHandle) {
	b.Helper()
	s := New(newTypes(b), nil, Options{InitialNodes: parents * (children + 1)})
	var leaves []NodeHandle
	for i := 0; i < parents; i++ {
		p := s.Create(s.Root(), "p")
		for j := 0; j < children; j++ {
			c := s.Create(p, "c")
			sr := Add[Velocity](s, c)
			sr.Value = mathx.Vec2{X: float32(i), Y: float32(j)}
			leaves = append(leaves, c)
		}
	}
	s.Flush()
	s.UpdateTransforms()
	return s, leaves
}

func BenchmarkTransformAllDirty(b *testing.B) {
	s, _ := buildScene(b, 5000, 9)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.markWorldDirty(s.Root())
		s.UpdateTransforms()
	}
}

func BenchmarkTransformTenPercentDirty(b *testing.B) {
	s, leaves := buildScene(b, 5000, 9)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for j := 0; j < len(leaves); j += 10 {
			s.SetPosition(leaves[j], mathx.Vec2{X: float32(i)})
		}
		s.UpdateTransforms()
	}
}

func BenchmarkQuery1(b *testing.B) {
	s, _ := buildScene(b, 5000, 9)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Query1[Velocity](s).Each(func(NodeHandle, *Velocity) {})
	}
}

func BenchmarkCreateDestroy(b *testing.B) {
	s, _ := buildScene(b, 100, 4)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		h := s.Create(s.Root(), "tmp")
		Add[Velocity](s, h)
		s.Destroy(h)
		s.Flush()
	}
}

func BenchmarkCreateSameName(b *testing.B) {
	const nodes = 1000
	for b.Loop() {
		s := New(newTypes(b), nil, Options{InitialNodes: nodes})
		for range nodes {
			s.Create(s.Root(), "Bullet")
		}
		s.Flush()
	}
}

func BenchmarkMoveAndReadWorld(b *testing.B) {
	s, leaves := buildScene(b, 100, 9)
	b.ReportAllocs()
	for b.Loop() {
		for i, h := range leaves {
			s.SetPosition(h, mathx.Vec2{X: float32(i)})
			s.WorldPosition(h)
		}
	}
}

func BenchmarkAddRemoveComponents(b *testing.B) {
	const nodes = 1000
	s := New(newTypes(b), nil, Options{InitialNodes: nodes})
	hs := make([]NodeHandle, nodes)
	for i := range hs {
		hs[i] = s.Create(s.Root(), "n"+strconv.Itoa(i))
	}
	s.Flush()
	b.ReportAllocs()
	for b.Loop() {
		for _, h := range hs {
			Add[Velocity](s, h)
		}
		s.Flush()
		for i := range hs {
			Remove[Velocity](s, hs[len(hs)-1-i])
		}
		s.Flush()
	}
}
