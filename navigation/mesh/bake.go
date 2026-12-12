package mesh

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"aego/contracts/shapes2d"

	"aego/core/mathx"
	"aego/core/rewind"
)

const (
	MaxRegions  = 256
	MaxVertices = 64
)

type meshEdge struct {
	a, b mathx.Vec2
}

func edgeKey(a, b mathx.Vec2) meshEdge {
	if a.X > b.X || a.X == b.X && a.Y > b.Y {
		a, b = b, a
	}
	return meshEdge{a, b}
}

// BakeNavMesh2D connects simple walkable outlines along their matching world
// edges. Gaps in the supplied floor remain holes. Bounds are checked before
// decomposition or portal allocation.
func BakeNavMesh2D(outlines [][]mathx.Vec2, radius float32) (*NavMesh2D, error) {
	if !(radius >= 0) || math.IsInf(float64(radius), 0) || len(outlines) == 0 || len(outlines) > MaxRegions {
		return nil, fmt.Errorf("invalid navigation mesh bounds or radius")
	}
	mesh := NewNavMesh2D(radius)
	owners := make(map[meshEdge]int)
	hash := rewind.NewHasher()
	hash.Int(1)
	hash.F32(radius)
	floors := make([][]mathx.Vec2, 0, len(outlines))
	for i, points := range outlines {
		if len(points) < 3 || len(points) > MaxVertices || shapes2d.ValidateContour(points, true) != nil {
			return nil, fmt.Errorf("invalid navigation polygon %d", i)
		}
		pieces := [][]mathx.Vec2{points}
		if !shapes2d.IsConvex(points) {
			pieces = shapes2d.ConvexPieces(points, 3)
		}
		if len(pieces) == 0 {
			return nil, fmt.Errorf("cannot triangulate navigation polygon %d", i)
		}
		if len(pieces) > MaxRegions-len(floors) {
			return nil, ErrBudget
		}
		for _, piece := range pieces {
			if mesh.AddConvexPolygon(piece, 1, 0) < 0 {
				return nil, fmt.Errorf("navigation polygon %d is invalid or too narrow for clearance %g", i, radius)
			}
			floors = append(floors, piece)
		}
		hash.Int(len(points))
		for _, v := range points {
			hash.F32(v.X)
			hash.F32(v.Y)
		}
	}
	for i, points := range floors {
		for j, a := range points {
			b := points[(j+1)%len(points)]
			key := edgeKey(a, b)
			other, shared := owners[key]
			if !shared {
				owners[key] = i
				continue
			}
			if other < 0 || shapes2d.Orientation(a, b, mesh.Polygons[other].Center)*shapes2d.Orientation(a, b, mesh.Polygons[i].Center) >= 0 {
				return nil, fmt.Errorf("navigation polygon %d overlaps another floor at a shared edge", i)
			}
			mesh.connectFloors(other, i, a, b, floors[other], points)
			owners[key] = -1
		}
	}
	mesh.SourceHash = hash.Sum()
	mesh.RevisionCounter = binary.LittleEndian.Uint64(mesh.SourceHash[:8])
	return mesh, nil
}

// The centre of an agent can cross the band between two inset floors. Include
// that band in both point lookup and the funnel corridor, reserving clearance
// against every outer edge of the adjoining floors.
func (m *NavMesh2D) connectFloors(first, second int, a, b mathx.Vec2, left, right []mathx.Vec2) {
	if m.AgentRadius == 0 {
		m.connect(first, second, a, b)
		return
	}
	dx, dy := float64(b.X)-float64(a.X), float64(b.Y)-float64(a.Y)
	length := math.Hypot(dx, dy)
	r := float64(m.AgentRadius)
	lo, hi := r, length-r
	if hi <= lo {
		return
	}
	tx, ty := dx/length, dy/length
	nx, ny := -ty, tx
	if shapes2d.Orientation(a, b, m.Polygons[first].Center) < 0 {
		nx, ny = -nx, -ny
	}
	clip := func(poly []mathx.Vec2, center mathx.Vec2, side float64) bool {
		x, y := float64(a.X)+side*r*nx, float64(a.Y)+side*r*ny
		for i, v := range poly {
			w := poly[(i+1)%len(poly)]
			if edgeKey(v, w) == edgeKey(a, b) {
				continue
			}
			ex, ey := float64(w.X)-float64(v.X), float64(w.Y)-float64(v.Y)
			sign := math.Copysign(1, shapes2d.Orientation(v, w, center))
			d := sign*(ex*(y-float64(v.Y))-ey*(x-float64(v.X))) - r*math.Hypot(ex, ey)
			slope := sign * (ex*ty - ey*tx)
			switch {
			case slope > 0:
				lo = max(lo, -d/slope)
			case slope < 0:
				hi = min(hi, -d/slope)
			case d < 0:
				return false
			}
		}
		return hi > lo
	}
	if !clip(left, m.Polygons[first].Center, 1) || !clip(right, m.Polygons[second].Center, -1) {
		return
	}
	point := func(t, side float64) mathx.Vec2 {
		return mathx.V2(float32(float64(a.X)+tx*t+side*r*nx), float32(float64(a.Y)+ty*t+side*r*ny))
	}
	p, q, u, v := point(lo, 1), point(hi, 1), point(hi, -1), point(lo, -1)
	if p == q || q == u || u == v || p == v {
		return
	}
	bridge := m.addRegion([]mathx.Vec2{p, q, u, v}, 1, 0)
	m.connect(first, bridge, p, q)
	m.connect(bridge, second, u, v)
}

var ErrBudget = errors.New("navigation mesh exceeds the region or vertex limit")
