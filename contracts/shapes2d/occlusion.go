package shapes2d

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
)

// OcclusionSource publishes authored shadow contours in owner-local coordinates.
const OcclusionSourceID = "shapes2d.occlusion"

type OcclusionSource interface {
	VisitOccluders(visible func(ids.NodeID) bool, visit func(ID, ids.NodeID, []mathx.Vec2, bool) bool) (ids.NodeID, error)
}
