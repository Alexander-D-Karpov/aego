package tiles

import (
	"fmt"
	"maps"
)

// ElevationThresholds classifies a unit-range field into water, land and mountains.
type ElevationThresholds struct {
	Water, Mountain float32
}

func DefaultElevationThresholds() ElevationThresholds { return ElevationThresholds{.47, .56} }

func (t ElevationThresholds) Valid() bool {
	return t.Water >= 0 && t.Water <= t.Mountain && t.Mountain <= 1
}

// ElevationClass uses unit-range field values at cell centers.
func ElevationClass(unit float32) int32 {
	return DefaultElevationThresholds().Class(unit)
}

func (t ElevationThresholds) Class(unit float32) int32 {
	switch {
	case unit < t.Water:
		return 1
	case unit >= t.Mountain:
		return 3
	default:
		return 2
	}
}

// PrepareNoiseMask compares the last generated cells with the current logical
// layer. Locked, hand-painted and hand-erased cells survive regeneration.
func PrepareNoiseMask(tm *Tilemap2D, generated map[CellCoord]int32) (gridData, ownedData string, err error) {
	if len(generated) > 256*256 {
		return "", "", fmt.Errorf("noise mask exceeds 256×256 cells")
	}
	current, err := tm.IntGridMapChecked()
	if err != nil {
		return "", "", err
	}
	if EncodeIntGrid(current) != tm.IntGridData {
		return "", "", fmt.Errorf("commit pending IntGrid edits before baking")
	}
	locked, err := tm.LockedMapChecked()
	if err != nil {
		return "", "", err
	}
	owned, err := DecodeIntGridChecked(tm.NoiseBakeData)
	if err != nil {
		return "", "", err
	}
	next := maps.Clone(current)
	baseline := make(map[CellCoord]int32, len(generated))
	for cell, old := range owned {
		if _, keep := generated[cell]; !keep {
			if locked[cell] || current[cell] != old {
				baseline[cell] = old
			} else {
				delete(next, cell)
			}
		}
	}
	for cell, value := range generated {
		if value < 1 || value > 3 {
			return "", "", fmt.Errorf("invalid elevation class %d", value)
		}
		old, ours := owned[cell]
		if ours && (locked[cell] || old != current[cell]) {
			// Retain the previous baseline so an erased override stays erased on the next bake.
			baseline[cell] = old
			continue
		}
		if locked[cell] || (!ours && current[cell] != 0) {
			continue
		}
		next[cell], baseline[cell] = value, value
	}
	if len(baseline) > 256*256 {
		return "", "", fmt.Errorf("noise mask ownership exceeds 65536 cells including manual overrides")
	}
	return EncodeIntGrid(next), EncodeIntGrid(baseline), nil
}
