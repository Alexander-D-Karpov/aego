package shaped

import (
	"fmt"
	"image"
	"math"

	"go.akarpov.ru/aego/render/text/internal/typelib/typesetting/font"
	ot "go.akarpov.ru/aego/render/text/internal/typelib/typesetting/font/opentype"
	"go.akarpov.ru/aego/render/text/internal/typelib/ximage/vector"
)

type Mask struct {
	Image     *image.Alpha
	Left, Top int
}

func (f *Face) Raster(id uint32, pixels int) (m Mask, err error) {
	if id == uint32(font.EmptyGlyph) {
		return m, nil
	}
	if f == nil || pixels < 1 || pixels > 512 || id > 65535 {
		return m, fmt.Errorf("invalid outline request")
	}
	defer func() {
		if recover() != nil {
			m = Mask{}
			err = fmt.Errorf("invalid outline")
		}
	}()
	o, ok := f.face.GlyphDataOutline(font.GID(id))
	if !ok {
		return m, fmt.Errorf("missing outline for glyph %d", id)
	}
	if len(o.Segments) == 0 {
		return m, nil
	}
	if len(o.Segments) > 16384 {
		return m, fmt.Errorf("outline exceeds segment budget")
	}
	scale := float32(pixels) / float32(f.face.Upem())
	x0, y0, x1, y1 := float32(math.MaxFloat32), float32(math.MaxFloat32), float32(-math.MaxFloat32), float32(-math.MaxFloat32)
	for _, seg := range o.Segments {
		for _, pt := range seg.ArgsSlice() {
			x, y := pt.X*scale, -pt.Y*scale
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
		}
	}
	if !(x0 >= -4096 && x1 <= 4096 && y0 >= -4096 && y1 <= 4096) {
		return m, fmt.Errorf("invalid glyph bounds")
	}
	m.Left, m.Top = int(math.Floor(float64(x0))), int(math.Floor(float64(y0)))
	w, h := int(math.Ceil(float64(x1)))-m.Left, int(math.Ceil(float64(y1)))-m.Top
	if w <= 0 || h <= 0 {
		return m, nil
	}
	if w > 1022 || h > 1022 {
		return m, fmt.Errorf("glyph exceeds page size")
	}
	z := vector.NewRasterizer(w, h)
	open := false
	for _, s := range o.Segments {
		var pts [3]ot.SegmentPoint
		for i, pt := range s.ArgsSlice() {
			pts[i] = ot.SegmentPoint{X: pt.X*scale - float32(m.Left), Y: -pt.Y*scale - float32(m.Top)}
		}
		a, b, c := pts[0], pts[1], pts[2]
		switch s.Op {
		case ot.SegmentOpMoveTo:
			if open {
				z.ClosePath()
			}
			z.MoveTo(a.X, a.Y)
			open = true
		case ot.SegmentOpLineTo:
			z.LineTo(a.X, a.Y)
		case ot.SegmentOpQuadTo:
			z.QuadTo(a.X, a.Y, b.X, b.Y)
		case ot.SegmentOpCubeTo:
			z.CubeTo(a.X, a.Y, b.X, b.Y, c.X, c.Y)
		}
	}
	if open {
		z.ClosePath()
	}
	m.Image = image.NewAlpha(image.Rect(0, 0, w, h))
	z.Draw(m.Image, m.Image.Bounds(), image.Opaque, image.Point{})
	return m, nil
}
