// Package grid2d maps cells to local and world positions independently of tile storage.
package grid2d

import (
	"math"

	"go.akarpov.ru/aego/core/mathx"
)

type Projection uint8

const (
	ProjOrtho Projection = iota
	ProjDiamondIso
)

type CellCoord struct {
	X, Y int32
}

type CellRect struct {
	MinX, MinY int32
	MaxX, MaxY int32
}

func (r CellRect) Width() int32 {
	if r.MaxX < r.MinX {
		return 0
	}
	return r.MaxX - r.MinX + 1
}

func (r CellRect) Height() int32 {
	if r.MaxY < r.MinY {
		return 0
	}
	return r.MaxY - r.MinY + 1
}

func (r CellRect) Contains(c CellCoord) bool {
	return c.X >= r.MinX && c.X <= r.MaxX && c.Y >= r.MinY && c.Y <= r.MaxY
}

// GridSpec is the shared coordinate specification across rendering, picking, brushes, snapping and navigation.
type GridSpec struct {
	Origin        mathx.Vec2
	CellSize      mathx.Vec2 // In world units (or pixels divided by PixelsPerUnit)
	PixelsPerUnit float32
	Projection    Projection
}

func DefaultGridSpec() GridSpec {
	return GridSpec{
		CellSize:      mathx.V2(1, 1),
		PixelsPerUnit: 16,
		Projection:    ProjOrtho,
	}
}

func (g GridSpec) WithDefaults() GridSpec {
	if g.CellSize.X <= 0 {
		g.CellSize.X = 1
	}
	if g.CellSize.Y <= 0 {
		g.CellSize.Y = 1
	}
	if g.PixelsPerUnit <= 0 {
		g.PixelsPerUnit = 16
	}
	return g
}

// CellToLocal returns the top-left (Ortho) or top-vertex (DiamondIso) local position of cell c.
func (g GridSpec) CellToLocal(c CellCoord) mathx.Vec2 {
	g = g.WithDefaults()
	fx, fy := float32(c.X), float32(c.Y)
	switch g.Projection {
	case ProjDiamondIso:
		halfW := g.CellSize.X * 0.5
		halfH := g.CellSize.Y * 0.5
		return mathx.V2(
			g.Origin.X+(fx-fy)*halfW,
			g.Origin.Y+(fx+fy)*halfH,
		)
	default:
		return mathx.V2(
			g.Origin.X+fx*g.CellSize.X,
			g.Origin.Y+fy*g.CellSize.Y,
		)
	}
}

func (g GridSpec) CellCenterLocal(c CellCoord) mathx.Vec2 {
	g = g.WithDefaults()
	switch g.Projection {
	case ProjDiamondIso:
		top := g.CellToLocal(c)
		return mathx.V2(top.X, top.Y+g.CellSize.Y*0.5)
	default:
		tl := g.CellToLocal(c)
		return mathx.V2(tl.X+g.CellSize.X*0.5, tl.Y+g.CellSize.Y*0.5)
	}
}

// LocalToCell maps a node-local point to its owning cell using half-open [min, max) boundaries via math.Floor.
func (g GridSpec) LocalToCell(local mathx.Vec2) CellCoord {
	cell, _ := g.LocalToCellChecked(local)
	return cell
}

func (g GridSpec) LocalToCellChecked(local mathx.Vec2) (CellCoord, bool) {
	g = g.WithDefaults()
	x := (float64(local.X) - float64(g.Origin.X)) / float64(g.CellSize.X)
	y := (float64(local.Y) - float64(g.Origin.Y)) / float64(g.CellSize.Y)
	if g.Projection == ProjDiamondIso {
		x, y = y+x, y-x
	}
	if !(x >= math.MinInt32 && x < 1<<31 && y >= math.MinInt32 && y < 1<<31) {
		return CellCoord{}, false
	}
	return CellCoord{X: int32(math.Floor(x)), Y: int32(math.Floor(y))}, true
}

func (g GridSpec) CellToWorld(ownerWorld mathx.Mat3, c CellCoord) mathx.Vec2 {
	return ownerWorld.Apply(g.CellToLocal(c))
}

// WorldToCell applies the inverse of ownerWorld first; rejects singular transforms and positions outside the grid coordinate range.
func (g GridSpec) WorldToCell(ownerWorld mathx.Mat3, world mathx.Vec2) (CellCoord, bool) {
	inv, ok := ownerWorld.Inverse()
	if !ok {
		return CellCoord{}, false
	}
	return g.LocalToCellChecked(inv.Apply(world))
}

// BresenhamLine interpolates all cells between a and b without gaps on fast pointer movement.
func BresenhamLine(a, b CellCoord, dst []CellCoord) []CellCoord {
	x0, y0 := a.X, a.Y
	x1, y1 := b.X, b.Y
	dx := int64(x1) - int64(x0)
	if dx < 0 {
		dx = -dx
	}
	dy := int64(y1) - int64(y0)
	if dy > 0 {
		dy = -dy
	}
	sx := int32(-1)
	if x0 < x1 {
		sx = 1
	}
	sy := int32(-1)
	if y0 < y1 {
		sy = 1
	}
	err := dx + dy
	for {
		dst = append(dst, CellCoord{X: x0, Y: y0})
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := 2 * err
		if e2 >= dy {
			if x0 == x1 {
				break
			}
			err += dy
			x0 += sx
		}
		if e2 <= dx {
			if y0 == y1 {
				break
			}
			err += dx
			y0 += sy
		}
	}
	return dst
}
