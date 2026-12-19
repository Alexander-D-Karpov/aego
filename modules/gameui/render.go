package gameui

import (
	"aego/core/mathx"
	"aego/engine"
	"aego/format/uidoc"
	"aego/gpu"
	"aego/platform"
	"aego/render"
	"aego/render/text"
	"aego/render/view"
	"aego/scene/frame"
	"aego/ui/draw"
)

// SetOutput sets a player's normalized viewport. An empty rectangle restores the full output.
func (h *Host) SetOutput(player int, area mathx.Rect) bool {
	if uint(player) >= uint(len(h.outputs)) {
		return false
	}
	if area != (mathx.Rect{}) && !(area.W > 0 && area.H > 0 && area.X >= 0 && area.Y >= 0 && area.X+area.W <= 1 && area.Y+area.H <= 1) {
		return false
	}
	h.outputs[player] = area
	return true
}

func (h *Host) SetReadability(textScale, safePadding float32) bool {
	if !(textScale >= .5 && textScale <= 4 && safePadding >= 0 && safePadding <= 4096) {
		return false
	}
	h.textScale, h.safePadding = textScale, safePadding
	return true
}

func (h *Host) layout(width, height int) {
	in := h.surface
	ratio := in.Density
	if ratio <= 0 {
		ratio = 1
	}
	physical := mathx.Rect{W: float32(width), H: float32(height)}
	logical := mathx.Rect{W: float32(in.LogicalW), H: float32(in.LogicalH)}
	if logical.W <= 0 || logical.H <= 0 {
		logical.W, logical.H = physical.W/ratio, physical.H/ratio
	}
	a := in.SafeInsets
	display := uidoc.Surface{Pixels: physical, Input: logical, Safe: mathx.Rect{X: a[0], Y: a[1], W: logical.W - a[0] - a[2], H: logical.H - a[1] - a[3]}}
	textScale := h.textScale
	if textScale == 0 {
		textScale = 1
	}

	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		if s.template == nil || width <= 0 || height <= 0 || s.root.validate() != nil {
			s.scale = 0
			h.cancel(key)
			continue
		}
		out := physical
		if p := s.root.Player; p >= 0 && h.outputs[p].W > 0 {
			out = uidoc.Fraction(physical, h.outputs[p])
		}
		v := s.template.Root.Viewport(display, out, s.root.Scale, textScale, h.safePadding)
		if v.Scale <= 0 {
			s.scale = 0
			h.cancel(key)
			continue
		}
		if s.scale > 0 && v == s.viewport && !s.layoutDirty {
			continue
		}
		s.scale, s.viewport, s.layoutDirty = v.Scale, v, false
		area := mathx.Rect{X: out.X / v.Scale, Y: out.Y / v.Scale, W: out.W / v.Scale, H: out.H / v.Scale}
		s.boxes = s.template.Layout(s.boxes, uidoc.Pass{Canvas: v.Canvas, Safe: v.Safe, Output: area, PixelScale: v.Scale, Measure: func(i int, width float32) mathx.Vec2 { return h.measure(s, i, width) }, Scroll: func(i int) mathx.Vec2 { return s.state[i].scroll }})
		for i := range s.state {
			l := &s.template.Items[i].Element.Layout
			if l.Flow == "scroll" || l.Overflow == "scroll" {
				s.state[i].scroll = s.boxes[i].Scroll
			}
		}
	}
}

type drawSystem struct{}

func (drawSystem) Run(ctx *engine.Context) {
	h := Of(ctx.World)
	if h == nil || len(h.order) == 0 && h.cursor == nil {
		return
	}
	fr := frame.Of(ctx)
	if fr == nil || fr.Renderer() == nil {
		return
	}
	out := fr.Output()
	if ctx.Engine != nil && out.Target.IsZero() {
		cursor, _ := ctx.Engine.Window().(platform.Cursorer)
		h.updateCursor(cursor)
	}
	if len(h.order) == 0 {
		return
	}
	h.layout(out.W, out.H)
	if out.W <= 0 || out.H <= 0 {
		return
	}
	if h.list == nil {
		h.list = draw.NewList(64)
	}
	rnd := fr.Renderer()
	font := rnd.UIFont()
	h.prepare(ctx.Engine, rnd)
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		if s.scale <= 0 {
			continue
		}
		h.list.Reset()
		h.paint(key, s)
		if h.list.Empty() {
			continue
		}
		sv := view.ScreenView(out.W, out.H, s.scale)
		sv.Target, sv.TargetW, sv.TargetH = out.Target, out.TargetW, out.TargetH
		sv.DoClear = false
		sv.Label = SystemDraw
		vf := rnd.View(sv)
		white := rnd.White()
		if font != nil && !font.White.IsZero() {
			white = font.White
		}
		h.list.Flush(vf, font, white, 0)
		vf.End()
	}
}

func (h *Host) SetHighContrast(enabled bool) { h.contrast = enabled }

func (h *Host) state(key slot, s *screen, i int) uidoc.State {
	var state uidoc.State
	if !s.boxes[i].Enabled {
		state |= uidoc.Disabled
	}
	if h.contrast {
		state |= uidoc.Contrast
	}
	t := s.at(key, i)
	for j := range h.inputs {
		p := &h.inputs[j]
		if p.hover == t {
			state |= uidoc.Hover
		}
		if p.focus == t {
			state |= uidoc.Focus
		}
		if p.capture == t {
			state |= uidoc.Pressed
		}
	}
	return state
}

func (h *Host) paint(key slot, s *screen) {
	l := h.list
	for i := range s.template.Items {
		p := &s.template.Items[i]
		w := &s.boxes[i]
		if !w.Visible || w.Clip.W <= 0 || w.Clip.H <= 0 {
			continue
		}
		e := &p.Element
		state := h.state(key, s, i)
		st := p.Style(state, nil)
		box := w.Bounds
		l.PushClip(w.Clip)
		if st.Fill.A > 0 {
			l.Rect(box, st.Fill)
		}
		if !st.Sprite.IsZero() && h.assets != nil {
			if src, ok := h.assets.Texture(st.Sprite); ok {
				sampler := h.fonts.linear
				if e.Appearance.PixelArt {
					sampler = h.fonts.nearest
				}
				var parts [9]imagePart
				n := imageParts(&parts, src, box, e.Appearance, s.scale)
				for j := range parts[:n] {
					l.Sampled(parts[j].region, parts[j].rect, st.Tint, sampler)
				}
			}
		}
		if st.BorderWidth > 0 && st.Border.A > 0 {
			l.RectOutline(box, st.Border, min(st.BorderWidth, box.W/2, box.H/2))
		}
		if e.Text != "" {
			if err := h.fonts.paint(l, box, &s.state[i], st, s.scale); err != nil {
				s.err = err
			}
		}
		if state&uidoc.Focus != 0 && w.Enabled {
			l.RectOutline(box, st.Focus, min(2, box.W/2, box.H/2))
		}
		l.PopClip()
	}
}

func (h *Host) prepare(e *engine.Engine, rnd *render.Renderer) {
	if h.fonts.device != rnd.Device() {
		if h.fonts.device != nil {
			h.fonts.close()
		}
		h.fonts.device = rnd.Device()
		h.fonts.linear = rnd.Sampler(gpu.SamplerDesc{MinFilter: gpu.FilterLinear, MagFilter: gpu.FilterLinear})
		h.fonts.nearest = rnd.Sampler(gpu.SamplerDesc{})
	}
	if h.fonts.baked == nil || h.fonts.baked.Texture.IsZero() {
		if e != nil {
			bakedFont, err := text.LoadFont(e.VFS(), rnd.Textures(), "engine://"+baked+".png", "engine://"+baked+".json")
			if err == nil {
				h.fonts.baked = bakedFont
			}
		}
	}
	h.fonts.atlas.Begin(rnd.Device())
}

func (h *Host) updateCursor(c platform.Cursorer) {
	if c != nil {
		for i := range h.inputs {
			hover := h.inputs[i].hover
			if s, ok := h.resolve(hover); ok {
				shape := platform.CursorDefault
				switch s.template.Items[hover.index].Style(uidoc.Hover, nil).Cursor {
				case "hand":
					shape = platform.CursorPointer
				case "text":
					shape = platform.CursorText
				case "crosshair":
					shape = platform.CursorCrosshair
				}
				c.SetCursor(shape)
				h.cursor = c
				return
			}
		}
	}
	if h.cursor != nil {
		h.cursor.SetCursor(platform.CursorDefault)
		h.cursor = nil
	}
}
