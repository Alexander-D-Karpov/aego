package tiles

import (
	"fmt"
	"slices"
)

type ImportManifest struct {
	SourcePath      string
	SourceHash      [32]byte
	ImporterVersion int
	SourceToAegoID  map[string]string
}

type CellConflict struct {
	Cell        CellCoord
	PrevImport  CellValue
	NewSource   CellValue
	LocalEdited CellValue
}

type ReimportDiff struct {
	PropertyEdits     []LayerPropertyChange `json:",omitempty"`
	PropertyConflicts []LayerPropertyChange `json:",omitempty"`
	AddedCells        []CellEdit
	UpdatedCells      []CellEdit
	RemovedCells      []CellEdit
	Conflicts         []CellConflict
}

func (d *ReimportDiff) HasConflicts() bool {
	return len(d.Conflicts) > 0 || len(d.PropertyConflicts) > 0
}

// ComputeReimportDiff compares the previous import, new source and current local layer.
func ComputeReimportDiff(prevBaseline, newSource, currentLocal *TilemapLayer) ReimportDiff {
	var diff ReimportDiff
	seen := map[CellCoord]bool{}

	collect := func(l *TilemapLayer) {
		if l == nil {
			return
		}
		var coords []ChunkCoord
		coords = l.ChunkCoords(coords)
		for _, cc := range coords {
			ch := l.Chunk(cc)
			if ch.IsEmpty() {
				continue
			}
			for ly := range ChunkSize {
				for lx := range ChunkSize {
					if !ch.At(lx, ly).IsEmpty() {
						seen[CellFromChunk(cc, lx, ly)] = true
					}
				}
			}
		}
	}
	collect(prevBaseline)
	collect(newSource)
	collect(currentLocal)

	cells := make([]CellCoord, 0, len(seen))
	for c := range seen {
		cells = append(cells, c)
	}
	slices.SortFunc(cells, compareCellCoord)

	get := func(l *TilemapLayer, c CellCoord) CellValue {
		if l == nil {
			return CellValue{}
		}
		return l.GetCell(c)
	}

	for _, c := range cells {
		prev := get(prevBaseline, c)
		next := get(newSource, c)
		local := get(currentLocal, c)

		// If the user edited this cell locally (local != prev)
		if local != prev {
			if next != prev && next != local {
				diff.Conflicts = append(diff.Conflicts, CellConflict{
					Cell:        c,
					PrevImport:  prev,
					NewSource:   next,
					LocalEdited: local,
				})
			}
			// If source did not change (next == prev), preserve local edit without diff
			continue
		}

		// User did not edit this cell locally (local == prev); apply source change if any
		if next == prev {
			continue
		}
		edit := CellEdit{Cell: c, Before: local, After: next}
		switch {
		case prev.IsEmpty() && !next.IsEmpty():
			diff.AddedCells = append(diff.AddedCells, edit)
		case !prev.IsEmpty() && next.IsEmpty():
			diff.RemovedCells = append(diff.RemovedCells, edit)
		default:
			diff.UpdatedCells = append(diff.UpdatedCells, edit)
		}
	}
	return diff
}

func checkMergeLayers(inputs ...*TilemapLayer) error {
	for _, input := range inputs {
		if len(input.chunks) > 4096 {
			return fmt.Errorf("layer merge exceeds 4096 chunks")
		}
		count := 0
		for _, chunk := range input.chunks {
			count += chunk.NonEmptyCount()
		}
		if count > 262144 {
			return fmt.Errorf("layer merge exceeds 262144 occupied cells")
		}
	}
	return nil
}
