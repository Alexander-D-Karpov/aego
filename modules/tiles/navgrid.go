package tiles

import "go.akarpov.ru/aego/modules/navigation/grid"

type (
	GridCellMeta = grid.GridCellMeta
	NavGrid2D    = grid.NavGrid2D
	NavGridQuery = grid.NavGridQuery
)

func NewNavGrid2D(spec GridSpec, bounds CellRect) *NavGrid2D {
	return grid.NewNavGrid2D(spec, bounds)
}

type tileCells struct {
	layer    *TilemapLayer
	metadata map[TileRef]GridCellMeta
	minCost  float32
}

func (s *tileCells) MinimumCost() float32 { return s.minCost }

func (s *tileCells) Cell(c CellCoord) (GridCellMeta, bool) {
	ref := s.layer.GetCell(c).Ref
	if ref.IsZero() {
		return GridCellMeta{Walkable: true, Cost: 1, Tags: 1}, true
	}
	meta, ok := s.metadata[ref]
	return meta, ok
}

// NewTileNavigation reads sparse occupancy on the scene thread.
func NewTileNavigation(layer *TilemapLayer, bounds CellRect) *NavGrid2D {
	return grid.NewFromSource(layer.Grid, bounds, layer.Revision, &tileCells{layer: layer, minCost: 1})
}
