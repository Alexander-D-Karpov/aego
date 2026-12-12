package shapes2d

import (
	"aego/core/ids"
	"aego/core/mathx"
)

// OcclusionSource publishes authored shadow contours in owner-local coordinates.
// The visitor may stop when the active frame's point or contour budget is full.
const OcclusionSourceID = "shapes2d.occlusion"

type OcclusionSource interface {
	VisitOccluders(visible func(ids.NodeID) bool, visit func(ID, ids.NodeID, []mathx.Vec2, bool) bool) (ids.NodeID, error)
}
