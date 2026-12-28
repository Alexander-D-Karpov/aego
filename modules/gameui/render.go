package gameui

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/modules/gameui/internal/nineslice"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/render"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene/frame"
	"go.akarpov.ru/aego/ui/draw"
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

// SetMargins reserves fractions of a screen's safe frame for other HUD layers.
func (h *Host) SetMargins(e ElementRef, left, top, right, bottom float32) bool {
	_, s := h.lookup(e)
	if s == nil || !(left >= 0 && top >= 0 && right >= 0 && bottom >= 0 && left+right < 1 && top+bottom < 1) {
		return false
	}
	s.margins = [4]float32{left, top, right, bottom}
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
	h.arrange(width, height, nil)
}

func (h *Host) arrange(width, height int, scrolling *screen) {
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
		if p := int(s.root.Player); p >= 0 {
			out = h.outputArea(p, width, height)
			if out.W == 0 || out.H == 0 {
				if s.scale > 0 {
					h.cancel(key)
				}
				s.scale = 0
				continue
			}
		}
		v := s.template.Root.Viewport(display, out, s.root.Scale*h.interfaceScale(), textScale, h.safePadding)
		if m := s.margins; m != [4]float32{} {
			v.Safe.X += m[0] * v.Safe.W
			v.Safe.Y += m[1] * v.Safe.H
			v.Safe.W *= 1 - (m[0] + m[2])
			v.Safe.H *= 1 - (m[1] + m[3])
		}
		if v.Scale <= 0 {
			s.scale = 0
			h.cancel(key)
			continue
		}
		if s.scale > 0 && v == s.viewport && !s.layoutDirty {
			continue
		}
		p := &h.profile
		start := p.Timing.begin()
		p.Layouts++
		p.Document, p.Owner = s.mounted, s.id
		p.ViewChanged = v != s.viewport
		if p.ViewChanged {
			p.Viewports++
		}
		// Keep the active control in view when a status message or a resize moves it.
		focused := -1
		if scrolling != s {
			for i := range h.inputs {
				t := h.inputs[i].focus
				if t.slot == key && t.index >= 0 && t.index < len(s.boxes) && h.usable(i, t, true) {
					focused = t.index
					break
				}
			}
		}
		s.scale, s.viewport, s.layoutDirty = v.Scale, v, false
		area := mathx.Rect{X: out.X / v.Scale, Y: out.Y / v.Scale, W: out.W / v.Scale, H: out.H / v.Scale}
		pass := uidoc.Pass{RTL: h.lang.game != nil && h.lang.game.RTL(), Canvas: v.Canvas, Safe: v.Safe, Output: area, Collapsed: s.collapsed, Disabled: func(i int) bool { v := s.state[i].bound; return v != nil && v.disabled }, PixelScale: v.Scale, Measure: func(i int, width float32) mathx.Vec2 { return h.measure(s, i, width) }, Scroll: func(i int) mathx.Vec2 { return s.state[i].scroll }}
		s.boxes = s.template.Layout(s.boxes, pass)
		if focused >= 0 && s.eligible(focused, false) && s.bring(focused) {
			s.layoutDirty = false
			s.boxes = s.template.Layout(s.boxes, pass)
			p.Layouts++
		}
		p.Timing.end(start, &p.Timing.Layout)
		for _, i := range s.modals {
			anchor := s.state[i].returnTo
			if anchor.slot == key && s.template.Items[i].Element.Kind == "popup" {
				s.template.PlacePopup(s.boxes, i, v.Safe, s.boxes[anchor.index].Clip, s.template.Items[i].Element.Control.Gap)
			}
		}
		for i := range s.state {
			if s.state[i].revealSelection {
				s.revealChoice(i)
			}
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
	if h == nil {
		return
	}
	if len(h.order) == 0 && !h.hasCaptions() && h.cursor == nil && h.textDevice == nil {
		h.movies.close()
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
		defer h.syncTextInput(ctx.Engine.Window())
	}
	h.movies.begin(h.world)
	defer h.movies.end()
	if len(h.order) == 0 && !h.hasCaptions() {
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
	h.placeWorldNotices(fr.Views(), fr.ViewOrder)
	timing := &h.profile.Timing
	h.fonts.timing = timing
	flush := func(scale float32, owner int, captions bool) {
		if h.list.Empty() {
			return
		}
		if timing.Enabled {
			batches, draws := rnd.SubmissionCounts()
			defer timing.output(owner).submitted(rnd, timing.begin(), batches, draws)
		}
		sv := view.ScreenView(out.W, out.H, scale)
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
		mirror := fr.CaptureOutput()
		dst := mirror.Target
		if dst != nil && dst.W == out.W && dst.H == out.H && ((captions && mirror.Captions) || (!captions && mirror.HUD)) {
			sv.Target, sv.TargetW, sv.TargetH = dst.Texture, dst.BucketW, dst.BucketH
			sv.Label = "capture.ui"
			vf = rnd.View(sv)
			h.list.Flush(vf, font, white, 0)
			vf.End()
		}
	}
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		if s.scale <= 0 {
			continue
		}
		h.list.Reset()
		start := timing.begin()
		h.paint(key, s)
		owner := int(s.root.Player)
		timing.end(start, &timing.output(owner).Paint)
		flush(s.scale, owner, false)
	}
	if h.hasCaptions() {
		h.list.Reset()
		start := timing.begin()
		h.paintCaptions(out.W, out.H)
		timing.end(start, &timing.Shared.Paint)
		flush(max(1, h.surface.Density), -1, true)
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
	if s.state[i].checked || s.state[i].open {
		state |= uidoc.Selected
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

func (h *Host) paintStyle(s *screen, i int, state uidoc.State) uidoc.Style {
	if h.noFlash {
		state &^= uidoc.Hover | uidoc.Pressed
	}
	st := s.template.Items[i].Style(state, nil)
	if hover := s.state[i].motion.hover; hover != nil && !h.noFlash && !h.contrast {
		st.Fill = hover.tint
	}
	return st
}
func (h *Host) paint(key slot, s *screen) { h.paintSample(key, s, uidoc.ElementID{}, 0, s.scale) }
func (h *Host) paintSample(key slot, s *screen, sample uidoc.ElementID, flags uidoc.State, scale float32) {
	l := paintList{h.list, 1 / scale}
	modal := s.modal()
	passes := 1
	if modal >= 0 {
		passes = 2
	}
	for pass := 0; pass < passes; pass++ {
		group := l.Mark()
		if pass == 1 {
			out := s.viewport.Output
			out.X /= s.scale
			out.Y /= s.scale
			out.W /= s.scale
			out.H /= s.scale
			l.Rect(out, mathx.ColorRGBA8(3, 9, 16, 150))
		}
		for i := range s.template.Items {
			if modal >= 0 && s.descendant(i, modal) != (pass == 1) {
				continue
			}
			p := &s.template.Items[i]
			w := &s.boxes[i]
			if !w.Visible || w.Clip.W <= 0 || w.Clip.H <= 0 {
				continue
			}
			e := &p.Element
			if h.scene != nil && e.Appearance.CaptionRegion != "" {
				continue
			}
			state := h.state(key, s, i)
			if flags != 0 && p.Key == sample {
				state |= flags
			}
			st := h.paintStyle(s, i, state)
			mirror := h.applyPortrait(s, e.Appearance, &st)
			mark := l.Mark()
			m := &s.state[i].motion
			box := w.Bounds
			l.PushClip(w.Clip)
			if st.Fill.A > 0 && e.Kind != "progress" {
				l.Rect(box, st.Fill)
			}
			if src, ok := h.imageSource(s, e, &st); ok {
				sampler := h.fonts.linear
				if e.Appearance.PixelArt {
					sampler = h.fonts.nearest
				}
				var parts [9]nineslice.Part
				appearance := e.Appearance
				appearance.FlipX = appearance.FlipX != mirror
				if appearance.Directional && h.lang.game != nil && h.lang.game.RTL() {
					appearance.FlipX = !appearance.FlipX
				}
				n := nineslice.Layout(&parts, src, box, appearance, s.scale)
				for j := range parts[:n] {
					l.Sampled(parts[j].Region, parts[j].Rect, st.Tint, sampler)
				}
			}
			if st.BorderWidth > 0 && st.Border.A > 0 {
				l.outline(box, st.Border, st.BorderWidth)
			}
			h.paintControl(l, s, i, box, st, state)
			if state&uidoc.Focus != 0 && w.Enabled {
				l.outline(box, st.Focus, 2)
			}
			l.PopClip()
			if m.hover != nil && m.hover.press != 0 && !h.reduced {
				l.TransformSince(mark, box.Center(), mathx.Vec2{Y: m.hover.press}, 1-.035*m.hover.press, 1)
			}
		}
		if pass == 1 {
			m := &s.state[modal].motion
			if m.active {
				u := m.progress
				l.TransformSince(group, s.boxes[modal].Bounds.Center(), mathx.Vec2{Y: 12 * (1 - u)}, .96+.04*u, u)
			}
		}
	}
	for i := range s.boxes {
		if b := &s.boxes[i]; s.scrollable(i) && b.Visible && b.Clip.W > 0 && b.Clip.H > 0 && b.Extent.Y > b.Bounds.H && s.scoped(i) {
			st := h.paintStyle(s, i, h.state(key, s, i))
			l.PushClip(b.Clip)
			h.scrollBar(b.Bounds, b.Bounds.H, b.Extent.Y, b.Scroll.Y, st.Indicator)
			l.PopClip()
		}
	}
	h.paintOverlays(l, key, s)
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
