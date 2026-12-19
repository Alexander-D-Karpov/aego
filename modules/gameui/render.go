package gameui

import (
	"aego/core/mathx"
	"aego/engine"
	"aego/render/text"
	"aego/render/view"
	"aego/scene/frame"
	"aego/ui/draw"
)

func (h *Host) layout(width, height int) {
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		if s.template == nil || width <= 0 || height <= 0 || s.root.validate() != nil {
			s.scale = 0
			h.cancel(key)
			continue
		}
		size := s.template.Root.Size
		scale := min(float32(width)/size.X, float32(height)/size.Y) * s.root.Scale
		if scale == s.scale && width == s.width && height == s.height {
			continue
		}
		s.scale, s.width, s.height = scale, width, height
		surface := mathx.Rect{W: float32(width) / scale, H: float32(height) / scale}
		s.boxes = s.template.Arrange(s.boxes, surface, 1)
	}
}

type drawSystem struct{}

func (drawSystem) Run(ctx *engine.Context) {
	h := Of(ctx.World)
	if h == nil || len(h.order) == 0 {
		return
	}
	fr := frame.Of(ctx)
	if fr == nil || fr.Renderer() == nil {
		return
	}
	out := fr.Output()
	h.layout(out.W, out.H)
	if out.W <= 0 || out.H <= 0 {
		return
	}
	if h.list == nil {
		h.list = draw.NewList(64)
	}
	rnd := fr.Renderer()
	font := rnd.UIFont()
	for _, key := range h.order {
		s, _ := h.arena.Get(key)
		if s.scale <= 0 {
			continue
		}
		h.list.Reset()
		h.paint(key, s, font)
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

func (h *Host) paint(key slot, s *screen, font *text.Font) {
	for i, p := range s.template.Items {
		w := &s.boxes[i]
		if !w.Visible || w.Clip.W <= 0 || w.Clip.H <= 0 {
			continue
		}
		e := &p.Element
		if e.Kind != "button" && e.Kind != "label" {
			continue
		}
		box := w.Bounds
		l := h.list
		l.PushClip(w.Clip)
		if e.Kind == "button" {
			t := s.at(key, i)
			hover, focus, pressed := false, false, false
			for j := range h.inputs {
				input := &h.inputs[j]
				hover = hover || input.hover == t
				focus = focus || input.focus == t
				pressed = pressed || input.capture == t
			}
			fill := mathx.ColorRGB8(35, 66, 99)
			switch {
			case !w.Enabled:
				fill = mathx.ColorRGB8(69, 77, 86)
			case pressed:
				fill = mathx.ColorRGB8(17, 41, 65)
			case hover:
				fill = mathx.ColorRGB8(25, 95, 120)
			}
			l.Rect(box, fill)
			if focus && w.Enabled {
				l.RectOutline(box, mathx.ColorRGB8(255, 199, 88), 2)
			}
		}
		if font != nil && e.Text != "" {
			l.Text(e.Text, box.Center().Sub(font.Measure(e.Text).Scale(.5)), mathx.Gray(1))
		}
		l.PopClip()
	}
}
