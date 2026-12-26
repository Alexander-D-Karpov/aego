package camera

import (
	"math"
	"strconv"

	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene"
)

type framing struct{ Min, Max, Margin float32 }
type localViews struct {
	framing framing
	session localplay.Session
	mask    uint8
}

func (s *Service) FramePlayers(low, high, margin float32) bool {
	if !(low > 0 && high >= low && high <= 1e6 && margin >= 0 && margin <= 1e6) {
		return false
	}
	s.local.framing = framing{low, high, margin}
	return true
}
func (s *Service) LocalViews() bool {
	if s.world == nil {
		return false
	}
	a, ok := engine.ServiceOf[localplay.Session](s.world, localplay.ServiceID)
	s.local.session = a
	return ok
}
func (s *Service) Layout() string {
	if s.LocalViews() {
		return s.local.session.Layout()
	}
	return ""
}
func (s *Service) PreviewLayout(mode string) bool {
	if !s.LocalViews() {
		return false
	}
	u, ok := s.local.session.(interface {
		SetLayout(string, localplay.Viewports) bool
	})
	return ok && u.SetLayout(mode, localplay.Viewports{})
}
func namedSeat(name string) int {
	if name == "" {
		return -1
	}
	if len(name) == 5 && name[:4] == "seat" && name[4] >= '0' && int(name[4]-'0') < localplay.MaxSeats {
		return int(name[4] - '0')
	}
	return -2
}
func (s *Service) OutputSeat(node scene.NodeHandle) int {
	if b, ok := scene.Get[CameraBrain2D](s.scene, node); ok {
		return namedSeat(b.Output)
	}
	return -1
}
func (s *Service) BeginViews(active uint8) {
	l := &s.local
	l.mask = 0
	if l.session.Layout() != "shared" {
		for p := range l.session.Players() {
			if l.session.Seat(p).Occupied() {
				l.mask |= 1 << p
			}
		}
		if active&l.mask != l.mask {
			l.mask = 0
		}
	}
	s.out("")
	for i := range l.session.Players() {
		if l.mask&(1<<i) != 0 {
			s.out("seat" + strconv.Itoa(i))
		}
	}
	for _, o := range s.outputs {
		p := namedSeat(o.name)
		if p == -1 && l.mask != 0 || p >= 0 && l.mask&(1<<p) == 0 {
			o.hasView = false
		}
	}
}
func (s *Service) Place(node scene.NodeHandle, v view.View, width, height int) (view.View, bool) {
	p := s.OutputSeat(node)
	switch p {
	case -2:
		return v, true
	case -1:
		return v, s.local.mask == 0
	}
	if s.local.mask&(1<<p) == 0 {
		return v, false
	}
	area := s.local.session.Output(p, width, height)
	if area.W <= 0 || area.H <= 0 {
		return v, false
	}
	v.Viewport = area
	v.OutputID = v.ID
	return v, true
}

func (s *Service) trackSeat(name string, v view.View, base Pose) Pose {
	session := s.local.session
	seat := namedSeat(name)
	if session == nil || seat == -2 {
		return base
	}
	var low, high mathx.Vec2
	n := 0
	for p := range session.Players() {
		a := session.Seat(p)
		if seat >= 0 && p != seat || !a.Occupied() || a.Actor.IsZero() {
			continue
		}
		h := s.scene.Handle(a.Actor)
		if h.IsZero() || !s.scene.EffectiveEnabled(h) {
			continue
		}
		m := s.scene.RenderWorld(h)
		pos := mathx.Vec2{X: m[6], Y: m[7]}
		if n == 0 {
			low = pos
			high = pos
		} else {
			low.X = min(low.X, pos.X)
			low.Y = min(low.Y, pos.Y)
			high.X = max(high.X, pos.X)
			high.Y = max(high.Y, pos.Y)
		}
		n++
	}
	if n == 0 {
		return base
	}
	base.Position = high.Add(low).Scale(.5)
	if seat >= 0 {
		return base
	}
	f := s.local.framing
	if f.Max == 0 {
		f = framing{min(8, max(.01, base.Zoom)), max(.01, base.Zoom), 2}
	}
	v.Camera.Zoom = 1
	unit := max(.00001, v.EffectiveZoom())
	size := high.Sub(low)
	sin, cos := math.Sincos(float64(base.Rotation))
	sn, cs := float32(math.Abs(sin)), float32(math.Abs(cos))
	w := max(.00001, size.X*cs+size.Y*sn+2*f.Margin)
	h := max(.00001, size.Y*cs+size.X*sn+2*f.Margin)
	area := v.LetterboxViewport()
	base.Zoom = mathx.Clamp(min(area.W/w, area.H/h)/unit, f.Min, f.Max)
	return base
}
func (s *Service) WorldToScreenOn(output string, position mathx.Vec2) (mathx.Vec2, bool) {
	v, ok := s.View(output)
	if !ok {
		return mathx.Vec2{}, false
	}
	return v.WorldToScreen(position), true
}
func (s *Service) ScreenToWorldOn(output string, pixel mathx.Vec2) (mathx.Vec2, bool) {
	v, ok := s.View(output)
	a := v.LetterboxViewport()
	if !ok || !(pixel.X >= a.X && pixel.X < a.X+a.W && pixel.Y >= a.Y && pixel.Y < a.Y+a.H) {
		return mathx.Vec2{}, false
	}
	return v.ScreenToWorld(pixel), true
}
