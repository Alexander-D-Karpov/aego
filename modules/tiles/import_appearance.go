package tiles

import (
	"fmt"
	"math"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
)

// importAppearance stores values in the same units and precision as the destination document.
type importAppearance struct {
	Origin  mathx.Vec2
	Tint    uint32
	Opacity float32
}

type LayerPropertyChange struct {
	Field                   string
	Previous, Source, Local string
	Value                   aetext.Value `json:"-"`
}

func appearanceChange[T comparable](d *ReimportDiff, field string, previous, source, local T, encode func(T) aetext.Value) {
	if previous == source || source == local {
		return
	}
	v := encode(source)
	change := LayerPropertyChange{field, aetext.FormatValue(encode(previous)), aetext.FormatValue(v), aetext.FormatValue(encode(local)), v}
	if local != previous {
		d.PropertyConflicts = append(d.PropertyConflicts, change)
	} else {
		d.PropertyEdits = append(d.PropertyEdits, change)
	}
}

func (d *ReimportDiff) mergeAppearance(old *importAppearance, grid GridSpec, visible bool, opacity float32, tint mathx.Color, tm *Tilemap2D) (*importAppearance, error) {
	neutral := importAppearance{Tint: 0xffffffff, Opacity: 1}
	previous := neutral
	if old != nil {
		previous = *old
	}
	cell := tm.GridSpec().CellSize
	source := importAppearance{Origin: mathx.V2(grid.Origin.X/grid.CellSize.X*cell.X, grid.Origin.Y/grid.CellSize.Y*cell.Y), Tint: tint.SRGBA32(), Opacity: opacity}
	finite := func(x float32) bool { return x >= -math.MaxFloat32 && x <= math.MaxFloat32 }
	if !finite(source.Origin.X) || !finite(source.Origin.Y) || !(opacity >= 0 && opacity <= 1) {
		return nil, fmt.Errorf("invalid imported layer offset or opacity")
	}
	if !visible {
		source.Opacity = 0
	}
	appearanceChange(d, "origin", previous.Origin, source.Origin, tm.Origin, func(v mathx.Vec2) aetext.Value { return aetext.List(aetext.Float32(v.X), aetext.Float32(v.Y)) })
	appearanceChange(d, "opacity", previous.Opacity, source.Opacity, tm.Opacity, aetext.Float32)
	appearanceChange(d, "tint", previous.Tint, source.Tint, tm.Tint.SRGBA32(), aetext.Color)
	if source == neutral {
		return nil, nil
	}
	return &source, nil
}
