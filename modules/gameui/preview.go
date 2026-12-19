package gameui

import (
	"aego/asset"
	"aego/core/mathx"
	"aego/engine"
	"aego/format/uidoc"
	"aego/render"
	"aego/ui/draw"
)

// Preview retains a single authoring viewport, with its own focus and font atlas.
type Preview struct {
	host Host
	key  slot
}

func (p *Preview) Close() { p.host.close(); p.key = slot{} }

func (p *Preview) Draw(dst *draw.List, area mathx.Rect, scale float32, boxes []uidoc.Box, t *uidoc.Template, e *engine.Engine, r *render.Renderer, assets asset.Resolver) ([]uidoc.Box, error) {
	if r == nil || e == nil || area.W < 1 || area.H < 1 || scale <= 0 {
		return t.Arrange(boxes, area, scale), nil
	}
	h := &p.host
	h.assets = assets
	h.prepare(e, r)
	s, ok := h.arena.Get(p.key)
	if !ok {
		p.key, s = h.arena.Alloc()
		s.root = DefaultRoot()
		h.list = draw.NewList(64)
	}
	rev := uint32(0)
	if assets != nil {
		rev = assets.Generation()
	}
	if s.template != t || s.revision != rev {
		s.revision = rev
		s.layoutDirty = true
		h.replace(p.key, s, t)
	}
	s.viewport.TextScale = 1
	s.scale = scale
	full := mathx.Rect{W: area.W / scale, H: area.H / scale}
	canvas := mathx.Rect{X: (full.W - t.Root.Size.X) * .5, Y: (full.H - t.Root.Size.Y) * .5, W: t.Root.Size.X, H: t.Root.Size.Y}
	if t.Root.Scaling.Responsive {
		canvas = full
	}
	if s.layoutDirty || s.viewport.Canvas != canvas || s.viewport.Output != area || len(s.boxes) == 0 {
		s.viewport.Canvas, s.viewport.Output, s.viewport.Safe = canvas, area, full
		s.boxes = t.Layout(s.boxes, uidoc.Pass{Canvas: canvas, Safe: full, Output: full, Collapsed: s.collapsed, PixelScale: scale, Measure: func(i int, width float32) mathx.Vec2 { return h.measure(s, i, width) }})
		s.layoutDirty = false
	}
	h.list.Reset()
	h.paint(p.key, s)
	dst.AppendScaled(h.list, mathx.Vec2{X: area.X, Y: area.Y}, scale)
	boxes = append(boxes[:0], s.boxes...)
	for i := range boxes {
		for _, rect := range []*mathx.Rect{&boxes[i].Bounds, &boxes[i].Clip} {
			rect.X = area.X + rect.X*scale
			rect.Y = area.Y + rect.Y*scale
			rect.W *= scale
			rect.H *= scale
		}
	}
	return boxes, s.err
}
