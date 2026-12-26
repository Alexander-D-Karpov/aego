package tiles

import (
	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/render/sprite"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene/frame"
)

// PortalTransitionHook receives successful arrivals for a project's named transition styles.
type PortalTransitionHook interface {
	OnPortalArrival(portal Portal2D)
}

const PortalTransitionService = ID + ".portalTransition"
const portalFadeSeconds = 0.35

func (m *LevelManager) startArrivalEffect(portal Portal2D) {
	m.fadeUntil = 0
	switch portal.Transition {
	case "", "none":
	case "fade":
		if m.world.Time != nil {
			m.fadeUntil = m.world.Time.Span(clock.Real).Elapsed + portalFadeSeconds
		}
	default:
		if hook, ok := engine.ServiceOf[PortalTransitionHook](m.world, PortalTransitionService); ok {
			hook.OnPortalArrival(portal)
		}
	}
}

// PortalFadeAlpha is the opacity of the destination fade at the current unscaled time. It is independent of simulation progress.
func (m *LevelManager) PortalFadeAlpha() float32 {
	if m.world.Time == nil || m.fadeUntil == 0 {
		return 0
	}
	return float32(max(0, min(1, (m.fadeUntil-m.world.Time.Span(clock.Real).Elapsed)/portalFadeSeconds)))
}

type portalFadeSystem struct{}

func (portalFadeSystem) Run(ctx *engine.Context) {
	manager := LevelsOf(ctx.World)
	if manager == nil {
		return
	}
	alpha := manager.PortalFadeAlpha()
	if alpha == 0 {
		return
	}
	r := frame.Of(ctx)
	if r == nil || r.Renderer() == nil {
		return
	}
	out := r.Output()
	if out.W <= 0 || out.H <= 0 {
		return
	}
	v := view.ScreenView(out.W, out.H, 1)
	v.Target, v.TargetW, v.TargetH = out.Target, out.TargetW, out.TargetH
	v.DoClear, v.Label = false, ID+".portalFade"
	draw := r.Renderer().View(v)
	draw.Sprite(sprite.Draw{Region: r.Renderer().White(), Size: mathx.V2(float32(out.W), float32(out.H)), Tint: mathx.Color{A: alpha}})
	draw.End()
}
