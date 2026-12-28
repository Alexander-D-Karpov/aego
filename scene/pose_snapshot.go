//go:build !aego_runtime && !aego_try && !aego_playground

package scene

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"

	"go.akarpov.ru/aego/core/rewind"
)

// PoseSnapshot restores local 2D transforms, layers and enabled flags in an unchanged scene.
type PoseSnapshot struct {
	scene  *Scene
	layout [32]byte
}

const maxPoseNodes = 1 << 18

var errPoseLayout = errors.New("pose snapshot requires a flushed 2D scene with unchanged hierarchy and components")

type poseRow struct {
	Transform Transform2D
	Layers    uint64
	Enabled   uint8
}

func (p poseRow) valid() bool {
	tr := p.Transform
	for _, v := range [...]float32{tr.Position.X, tr.Position.Y, tr.Scale.X, tr.Scale.Y, tr.Rotation} {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return false
		}
	}
	return p.Enabled <= 1
}

func poseLayout(s *Scene) ([32]byte, error) {
	if s == nil || s.Pending() != 0 || s.orderDirty || len(s.three) != 0 || s.defaultSpace != Space2D || len(s.preOrder) > maxPoseNodes || len(s.preOrder) == 0 {
		return [32]byte{}, errPoseLayout
	}
	h := rewind.NewHasher()
	h.String("aego.pose/1")
	s.hash(h, false)
	return h.Sum(), nil
}

// NewPoseSnapshot binds to the source layout before simulation. Component data must stay immutable.
func NewPoseSnapshot(s *Scene) (*PoseSnapshot, error) {
	key, err := poseLayout(s)
	if err != nil {
		return nil, err
	}
	return &PoseSnapshot{scene: s, layout: key}, nil
}

func (*PoseSnapshot) SnapshotVersion() uint16 { return 1 }

func (p *PoseSnapshot) SnapshotBytes() ([]byte, error) {
	s := p.scene
	if layout, err := poseLayout(s); err != nil || layout != p.layout {
		return nil, errPoseLayout
	}
	var out bytes.Buffer
	out.Grow(len(p.layout) + len(s.preOrder)*binary.Size(poseRow{}))
	out.Write(p.layout[:])
	for _, node := range s.preOrder {
		row := poseRow{Transform: s.Local(node), Layers: s.Layers(node)}
		if s.Enabled(node) {
			row.Enabled = 1
		}
		if !row.valid() {
			return nil, errors.New("non-finite node transform in pose snapshot")
		}
		if err := binary.Write(&out, binary.LittleEndian, row); err != nil {
			return nil, err
		}
	}
	return out.Bytes(), nil
}

func (p *PoseSnapshot) PrepareRestore(raw []byte) (func(), error) {
	s := p.scene
	if layout, err := poseLayout(s); err != nil || layout != p.layout || len(raw) != len(layout)+len(s.preOrder)*binary.Size(poseRow{}) || !bytes.Equal(raw[:len(layout)], layout[:]) {
		return nil, errPoseLayout
	}
	rows := make([]poseRow, len(s.preOrder))
	if _, err := binary.Decode(raw[len(p.layout):], binary.LittleEndian, rows); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if !row.valid() {
			return nil, errors.New("invalid pose snapshot row")
		}
	}
	return func() {
		for i, node := range s.preOrder {
			n, _ := s.nodes.Get(node)
			n.local = rows[i].Transform
			n.layers = rows[i].Layers
			n.set(flagEnabled, rows[i].Enabled != 0)
			n.set(flagWorldDirty, true)
		}
		s.UpdateTransforms()
		s.touch()
	}, nil
}
