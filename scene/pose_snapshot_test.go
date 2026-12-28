//go:build !aego_runtime && !aego_try && !aego_playground

package scene

import (
	"bytes"
	"math"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
)

func TestPoseSnapshot(t *testing.T) {
	create := func(id uint64) (*Scene, *PoseSnapshot, NodeHandle) {
		t.Helper()
		s := newScene(t)
		h := s.CreateWithID(s.Root(), "target", ids.NodeID{Hi: 1, Lo: id})
		Add[Health](s, h).Current = 3
		s.Flush()
		p, err := NewPoseSnapshot(s)
		if err != nil {
			t.Fatal(err)
		}
		return s, p, h
	}
	s, p, h := create(2)
	s.SetScale(h, mathx.V2(.25, 1.5))
	s.SetPosition(h, mathx.V2(-3, 2))
	s.SetRotation(h, -.75)
	s.SetLayers(h, 11)
	s.SetEnabled(h, false)
	raw, err := p.SnapshotBytes()
	if err != nil {
		t.Fatal(err)
	}
	_, wrong, _ := create(3)
	if _, err := wrong.PrepareRestore(raw); err == nil {
		t.Fatal("node substitution")
	}
	dst, codec, other := create(2)
	invalid := bytes.Clone(raw)
	invalid[len(invalid)-1] = 2
	for _, bad := range [][]byte{nil, invalid, raw[:len(raw)-1], append(bytes.Clone(raw), 0)} {
		if _, err := codec.PrepareRestore(bad); err == nil {
			t.Fatal("accepted damaged pose")
		}
	}
	apply, err := codec.PrepareRestore(raw)
	if err != nil || !dst.Enabled(other) || dst.Local(other) != IdentityTransform() {
		t.Fatal("preparation affected live scene", err)
	}
	clear(raw)
	apply()
	if dst.Enabled(other) || dst.EffectiveEnabled(other) || dst.Local(other) != s.Local(h) || dst.Layers(other) != 11 || dst.WorldPosition(other) != s.WorldPosition(h) {
		t.Fatal("incorrect pose after restore")
	}
	s.SetRotation(h, float32(math.NaN()))
	if _, err = p.SnapshotBytes(); err == nil {
		t.Fatal("non-finite pose")
	}
	hp, _ := Get[Health](dst, other)
	hp.Current++
	if _, err = codec.SnapshotBytes(); err == nil {
		t.Fatal("changed component")
	}
	hp.Current--
	dst.Destroy(other)
	if _, err = codec.SnapshotBytes(); err == nil {
		t.Fatal("pending destroy")
	}
	dst.Flush()
	if _, err = codec.SnapshotBytes(); err == nil {
		t.Fatal("missing node")
	}
}
