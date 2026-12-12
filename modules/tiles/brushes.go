package tiles

import (
	"context"
	"errors"
)

const DefaultFloodFillMaxCells = 65536

var ErrFloodFillBudget = errors.New("flood fill exceeds maximum cell budget or has unbounded empty layer")

// BresenhamLine interpolates all cells between a and b without gaps on fast pointer movement.
func BresenhamLine(a, b CellCoord, dst []CellCoord) []CellCoord {
	x0, y0 := a.X, a.Y
	x1, y1 := b.X, b.Y
	dx := x1 - x0
	if dx < 0 {
		dx = -dx
	}
	dy := y1 - y0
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

// StrokeAccumulator keeps the first Before and last After per cell, deduplicating Undo and omitting no-ops.
type StrokeAccumulator struct {
	layer  *TilemapLayer
	order  []CellCoord
	byCell map[CellCoord]CellEdit
}

func NewStrokeAccumulator(layer *TilemapLayer) *StrokeAccumulator {
	return &StrokeAccumulator{
		layer:  layer,
		byCell: map[CellCoord]CellEdit{},
	}
}

func (s *StrokeAccumulator) PaintCell(c CellCoord, after CellValue) {
	if s == nil || s.layer == nil {
		return
	}
	if existing, ok := s.byCell[c]; ok {
		existing.After = after
		s.byCell[c] = existing
		s.layer.SetCell(c, after)
		return
	}
	before := s.layer.GetCell(c)
	s.order = append(s.order, c)
	s.byCell[c] = CellEdit{Cell: c, Before: before, After: after}
	s.layer.SetCell(c, after)
}

func (s *StrokeAccumulator) PaintLine(from, to CellCoord, val CellValue) {
	var line []CellCoord
	line = BresenhamLine(from, to, line)
	for _, c := range line {
		s.PaintCell(c, val)
	}
}

// Cancel rolls back live preview changes without leaving empty chunks or dirty state.
func (s *StrokeAccumulator) Cancel() {
	if s == nil || s.layer == nil || len(s.order) == 0 {
		return
	}
	for i := len(s.order) - 1; i >= 0; i-- {
		c := s.order[i]
		e := s.byCell[c]
		s.layer.SetCell(c, e.Before)
	}
	clear(s.byCell)
	s.order = s.order[:0]
}

// Commit returns the deduplicated non-noop CellEdits for a single atomic Undo/Redo transaction.
func (s *StrokeAccumulator) Commit() []CellEdit {
	if s == nil || len(s.order) == 0 {
		return nil
	}
	out := make([]CellEdit, 0, len(s.order))
	for _, c := range s.order {
		e := s.byCell[c]
		if e.Before != e.After {
			out = append(out, e)
		}
	}
	return out
}

// FloodFill computes within explicit bounds and leaves the layer untouched on cancellation or maxCells overflow.
func FloodFill(ctx context.Context, layer *TilemapLayer, start CellCoord, replacement CellValue, explicitBounds *CellRect, maxCells int) ([]CellEdit, error) {
	if layer == nil {
		return nil, nil
	}
	if maxCells <= 0 {
		maxCells = DefaultFloodFillMaxCells
	}
	var bounds CellRect
	if explicitBounds != nil {
		bounds = *explicitBounds
	} else {
		var ok bool
		bounds, ok = layer.Bounds()
		if !ok {
			return nil, ErrFloodFillBudget
		}
	}
	if !bounds.Contains(start) {
		return nil, nil
	}
	target := layer.GetCell(start)
	if target == replacement {
		return nil, nil
	}

	visited := map[CellCoord]bool{start: true}
	queue := []CellCoord{start}
	var edits []CellEdit

	for len(queue) > 0 {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		cur := queue[0]
		queue = queue[1:]
		edits = append(edits, CellEdit{Cell: cur, Before: target, After: replacement})
		if len(edits) > maxCells {
			return nil, ErrFloodFillBudget
		}
		for _, off := range [4]CellCoord{{X: 0, Y: -1}, {X: 1, Y: 0}, {X: 0, Y: 1}, {X: -1, Y: 0}} {
			// Check the finite bounds before adding to a signed coordinate.
			if off.X < 0 && cur.X == bounds.MinX || off.X > 0 && cur.X == bounds.MaxX ||
				off.Y < 0 && cur.Y == bounds.MinY || off.Y > 0 && cur.Y == bounds.MaxY {
				continue
			}
			next := CellCoord{X: cur.X + off.X, Y: cur.Y + off.Y}
			if !bounds.Contains(next) || visited[next] {
				continue
			}
			if layer.GetCell(next) == target {
				visited[next] = true
				queue = append(queue, next)
			}
		}
	}
	return edits, nil
}
