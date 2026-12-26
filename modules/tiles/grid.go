package tiles

import (
	"go.akarpov.ru/aego/asset/tilechunks"

	"go.akarpov.ru/aego/core/grid2d"
)

const (
	ChunkSize      = tilechunks.Size
	ProjOrtho      = grid2d.ProjOrtho
	ProjDiamondIso = grid2d.ProjDiamondIso
)

type (
	Projection = grid2d.Projection
	CellCoord  = grid2d.CellCoord
	CellRect   = grid2d.CellRect
	GridSpec   = grid2d.GridSpec
)

func DefaultGridSpec() GridSpec { return grid2d.DefaultGridSpec() }
func BresenhamLine(a, b CellCoord, dst []CellCoord) []CellCoord {
	return grid2d.BresenhamLine(a, b, dst)
}

type ChunkCoord struct {
	X, Y int32
}

// FloorDiv performs Euclidean floor division for negative and positive coordinates.
func FloorDiv(a, b int32) int32 {
	if b <= 0 {
		return 0
	}
	q := a / b
	r := a % b
	if r < 0 {
		q--
	}
	return q
}

// FloorMod returns the non-negative remainder in [0, b-1].
func FloorMod(a, b int32) int32 {
	if b <= 0 {
		return 0
	}
	r := a % b
	if r < 0 {
		r += b
	}
	return r
}

// SplitCell decomposes any cell coordinate (including negative) into ChunkCoord and local [0..31] indices.
func SplitCell(c CellCoord) (ChunkCoord, int, int) {
	cx := FloorDiv(c.X, ChunkSize)
	cy := FloorDiv(c.Y, ChunkSize)
	lx := int(FloorMod(c.X, ChunkSize))
	ly := int(FloorMod(c.Y, ChunkSize))
	return ChunkCoord{X: cx, Y: cy}, lx, ly
}

func CellFromChunk(ch ChunkCoord, lx, ly int) CellCoord {
	return CellCoord{
		X: ch.X*ChunkSize + int32(lx),
		Y: ch.Y*ChunkSize + int32(ly),
	}
}
