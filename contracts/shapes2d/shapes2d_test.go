package shapes2d

import (
	"errors"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
)

func TestBufferOwnsPointsAndOffsetsSurviveGrowth(t *testing.T) {
	source := []mathx.Vec2{{}, {X: 1}, {Y: 1}}
	b := Buffer{}
	if err := b.Append(Contour{Key: "first", Closed: true}, source); err != nil {
		t.Fatal(err)
	}
	first := b.Contours[0]
	source[1].X = 99
	for i := 0; i < 20; i++ {
		if err := b.Append(Contour{Closed: true}, source); err != nil {
			t.Fatal(err)
		}
	}
	if got := b.Vertices(first); len(got) != 3 || got[1].X != 1 {
		t.Fatalf("first copied contour changed after growth: %v", got)
	}
	capacity := cap(b.Points)
	b.Reset()
	if len(b.Points) != 0 || len(b.Contours) != 0 || cap(b.Points) != capacity {
		t.Fatal("reset did not preserve reusable storage")
	}
	if got := b.Vertices(first); got != nil {
		t.Fatal("stale offsets outside reset buffer remained readable")
	}
}

func TestBufferBudgetsRejectWithoutAppending(t *testing.T) {
	b := Buffer{Limits: Limits{Contours: 2, Points: 5}}
	p := []mathx.Vec2{{}, {X: 1}, {Y: 1}}
	if err := b.Append(Contour{Closed: true}, p); err != nil {
		t.Fatal(err)
	}
	if err := b.Append(Contour{Closed: true}, p); !errors.Is(err, ErrBudget) {
		t.Fatalf("point budget: %v", err)
	}
	if len(b.Contours) != 1 || len(b.Points) != 3 {
		t.Fatal("failed append changed output")
	}
	if err := b.Append(Contour{}, p[:2]); err != nil {
		t.Fatal(err)
	}
	if err := b.Append(Contour{}, p[:2]); !errors.Is(err, ErrBudget) {
		t.Fatalf("contour budget: %v", err)
	}
	b.Reset()
	if err := b.Append(Contour{}, make([]mathx.Vec2, MaxContourPoints+1)); !errors.Is(err, ErrBudget) {
		t.Fatalf("per-contour budget: %v", err)
	}
	if err := (*Buffer)(nil).Append(Contour{}, p); !errors.Is(err, ErrBuffer) {
		t.Fatalf("nil buffer: %v", err)
	}
}

type mockProvider struct {
	node   ids.NodeID
	key    string
	points []mathx.Vec2
	err    error
}

func (m mockProvider) Append(node ids.NodeID, key string, dst *Buffer) error {
	if node != m.node {
		return ErrMissingNode
	}
	if key != "" && key != m.key {
		return ErrMissingShape
	}
	if m.err != nil {
		return m.err
	}
	return dst.Append(Contour{ID: ID{Node: node, Part: 1}, Owner: node, Key: m.key, Closed: true}, m.points)
}

func TestRegistryCombinesProvidersAndRollsBackOnError(t *testing.T) {
	n := ids.NewNodeID()
	tri := []mathx.Vec2{{}, {X: 2}, {Y: 2}}
	reg := NewRegistry()
	reg.Register("tiles", 20, mockProvider{node: n, key: "tile_chunk", points: tri})
	reg.Register("physics", 10, mockProvider{node: n, key: "box", points: tri})

	var buf Buffer
	if err := reg.Append(n, "", &buf); err != nil {
		t.Fatal(err)
	}
	if len(buf.Contours) != 2 || buf.Contours[0].Key != "box" || buf.Contours[1].Key != "tile_chunk" {
		t.Fatalf("unexpected contour order: %+v", buf.Contours)
	}

	// Register a failing provider and verify rollback leaves existing buffer intact.
	reg.Register("broken", 30, mockProvider{node: n, key: "bad", err: ErrBudget})
	buf.Reset()
	if err := reg.Append(n, "", &buf); !errors.Is(err, ErrBudget) {
		t.Fatalf("expected ErrBudget, got %v", err)
	}
	if len(buf.Contours) != 0 || len(buf.Points) != 0 {
		t.Fatalf("failed registry query left partial results: %d contours, %d points", len(buf.Contours), len(buf.Points))
	}
}
