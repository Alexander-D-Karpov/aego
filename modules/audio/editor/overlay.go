package editor

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/gizmo"
	"go.akarpov.ru/aego/editor/core/shape"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/render/debug"
	"go.akarpov.ru/aego/scene"
)

func drawZones(d *debug.Draw, s *scene.Scene, svc *audio.Service, col mathx.Color) {
	scene.Query1[audio.AudioZone2D](s).Each(func(h scene.NodeHandle, z *audio.AudioZone2D) {
		if !s.EffectiveEnabled(h) {
			return
		}
		m := s.RenderWorld(h)
		a := z.Area
		pts := [4]mathx.Vec2{{X: a.X, Y: a.Y}, {X: a.X + a.W, Y: a.Y}, {X: a.X + a.W, Y: a.Y + a.H}, {X: a.X, Y: a.Y + a.H}}
		tint := col
		if svc != nil && svc.Scene() == s {
			v := svc.Zone(h)
			if v.Winner {
				tint = colEar
				if v.Competing > 1 {
					tint = mathx.Color{R: 1, G: .53, B: .13, A: 1}
				}
				d.Line(m.Apply(mathx.V2(a.X, a.Y+a.H*.5)), m.Apply(mathx.V2(a.X+a.W*v.Weight, a.Y+a.H*.5)), tint)
			}
		}
		for i := range pts {
			d.Line(m.Apply(pts[i]), m.Apply(pts[(i+1)%4]), tint)
		}
		if w := min(z.EdgeWidth, a.W*.5, a.H*.5); w > 0 {
			inner := gizmo.RectHandles(mathx.Rect{X: a.X + w, Y: a.Y + w, W: a.W - 2*w, H: a.H - 2*w})
			for i := range 4 {
				d.Line(m.Apply(inner[i]), m.Apply(inner[(i+1)%4]), colDim)
			}
		}
	})
}

func (p *plugin) sceneOverlay(c *shape.OverlayCtx) {
	if c.Mode3D || c.Game || c.Debug == nil || c.Scene == nil || !p.ranges() {
		return
	}
	s := c.Scene
	drawZones(c.Debug, s, audio.Of(c.World), colDim)
	scene.Query1[audio.AudioSource2D](s).Each(func(h scene.NodeHandle, src *audio.AudioSource2D) {
		if src.Spatial && s.EffectiveEnabled(h) {
			c.Debug.Circle(s.WorldPosition(h), src.MaxDistance, 48, colDim)
		}
	})
}

func (p *plugin) gameOverlay(c *shape.OverlayCtx) {
	if c.Mode3D || c.Debug == nil || !p.ranges() {
		return
	}
	svc := audio.Of(c.World)
	if svc == nil {
		return
	}
	ear := svc.Listener()
	c.Debug.Cross(ear, c.Px*12, colEar)
	svc.EachVoice(func(v audio.VoiceInfo) {
		if !v.Spatial {
			return
		}
		col := colVoice
		col.A = 0.25 + 0.75*min(v.Gain, 1)
		c.Debug.Circle(v.Position, c.Px*6, 16, col)
		c.Debug.Line(v.Position, ear, col)
	})
	if c.Scene != nil {
		drawZones(c.Debug, c.Scene, svc, colZone)
	}
}
