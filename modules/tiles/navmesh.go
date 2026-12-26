package tiles

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/navigation/mesh"
)

type (
	NavMesh2D    = mesh.NavMesh2D
	NavMeshQuery = mesh.NavMeshQuery
	NavPortal    = mesh.NavPortal
	NavPoly      = mesh.NavPoly
)

func NewNavMesh2D(radius float32) *NavMesh2D { return mesh.NewNavMesh2D(radius) }
func InsetPolygon(poly []mathx.Vec2, radius float32) []mathx.Vec2 {
	return mesh.InsetPolygon(poly, radius)
}
func BakeNavMesh2D(outlines [][]mathx.Vec2, radius float32) (*NavMesh2D, error) {
	return mesh.BakeNavMesh2D(outlines, radius)
}
