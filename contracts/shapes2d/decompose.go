package shapes2d

import (
	"slices"

	"go.akarpov.ru/aego/core/mathx"
)

// ConvexPieces splits a simple polygon into convex pieces with at most maxVertices vertices.
func ConvexPieces(poly []mathx.Vec2, maxVertices int) [][]mathx.Vec2 {
	if len(poly) < 3 || maxVertices < 3 {
		return nil
	}
	if len(poly) <= maxVertices && IsConvex(poly) {
		cp := slices.Clone(poly)
		EnsureCCW(cp)
		return [][]mathx.Vec2{cp}
	}
	pts := slices.Clone(poly)
	EnsureCCW(pts)
	var tris [][]mathx.Vec2
	for len(pts) > 3 {
		earFound := false
		n := len(pts)
		for i := range n {
			prev := pts[(i+n-1)%n]
			cur := pts[i]
			next := pts[(i+1)%n]
			if Orientation(prev, cur, next) <= 0 {
				continue
			}
			inside := false
			for j := range n {
				if j == (i+n-1)%n || j == i || j == (i+1)%n {
					continue
				}
				if pointInTriangle(pts[j], prev, cur, next) {
					inside = true
					break
				}
			}
			if !inside {
				tris = append(tris, []mathx.Vec2{prev, cur, next})
				pts = slices.Delete(pts, i, i+1)
				earFound = true
				break
			}
		}
		if !earFound {
			return nil
		}
	}
	if len(pts) == 3 {
		tris = append(tris, []mathx.Vec2{pts[0], pts[1], pts[2]})
	}
	return tris
}

func IsConvex(pts []mathx.Vec2) bool {
	n := len(pts)
	if n < 3 {
		return false
	}
	var sign int
	for i := range n {
		c := Orientation(pts[i], pts[(i+1)%n], pts[(i+2)%n])
		if c > 0 {
			if sign < 0 {
				return false
			}
			sign = 1
		} else if c < 0 {
			if sign > 0 {
				return false
			}
			sign = -1
		}
	}
	return sign != 0
}

func EnsureCCW(pts []mathx.Vec2) {
	var area float64
	for i := 1; i+1 < len(pts); i++ {
		area += Orientation(pts[0], pts[i], pts[i+1])
	}
	if area < 0 {
		slices.Reverse(pts)
	}
}

func pointInTriangle(p, a, b, c mathx.Vec2) bool {
	c1 := Orientation(a, b, p)
	c2 := Orientation(b, c, p)
	c3 := Orientation(c, a, p)
	return c1 >= 0 && c2 >= 0 && c3 >= 0
}
