package physics2d

import (
	"aego/core/mathx"
	"aego/scene"
)

// StaticGeometry supplies immutable, node-local geometry to the physics world.
// Each chunk owns its groups until it is rebuilt. Order is stable across visits.
const StaticGeometryID = "physics2d.staticGeometry"

type StaticChunkID struct {
	Node   scene.NodeHandle
	Source string
	X, Y   int32
}

// ChainNeighbors supplies the adjacent points of an open contour split across chunks.
type ChainNeighbors struct {
	Prev, Next       mathx.Vec2
	HasPrev, HasNext bool
}

type StaticSurface struct {
	Layer                 uint8
	Mask                  uint32
	Friction, Restitution float32
	Sensor, OneWay        bool
	Polygons, Chains      [][]mathx.Vec2
	ChainNeighbors        []ChainNeighbors
}

type StaticChunk struct {
	ID     StaticChunkID
	Groups []StaticSurface
}

type StaticGeometry interface {
	VisitStaticChunks(func(*StaticChunk))
}
