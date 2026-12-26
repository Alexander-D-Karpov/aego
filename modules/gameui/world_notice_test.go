package gameui

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/render/view"
)

func TestWorldNoticeProjectionAndSeat(t *testing.T) {
	h, _, s := controls(t, controlSource(`notice worldAnchor=true open=true text="Incoming" rect=[0,0,100,32] tooltipDelay=2`))
	order := func(i int) int32 { return int32(i) }
	left := view.View{Viewport: mathx.Rect{W: 200, H: 240}, Camera: view.Camera2D{Zoom: 10}}
	right := left
	right.Viewport.X = 200
	views := []view.View{left, right}
	h.SetOutput(0, mathx.Rect{W: .5, H: 1})
	h.SetOutput(1, mathx.Rect{X: .5, W: .5, H: 1})
	h.SetReadability(1, 8)
	h.layout(400, 240)
	locate := func(x, y float32) mathx.Rect {
		t.Helper()
		h.scene.SetPosition(s.node, mathx.Vec2{X: x, Y: y})
		h.scene.UpdateTransforms()
		h.placeWorldNotices(views, order)
		b := s.boxes[1]
		if b.Clip.W > 0 {
			if s.eligible(1, true) || !h.hit(0, b.Bounds.Center().Scale(s.scale)).slot.IsZero() {
				t.Fatal("intercepted gameplay")
			}
			if !s.viewport.Safe.Contains(b.Bounds.Center()) {
				t.Fatal("out of safe area", b, s.viewport)
			}
		}
		return b.Clip
	}
	a := locate(0, 0)
	if a.W <= 0 || a.Center().X*s.scale != 100 || a.Y+a.H >= 120/s.scale {
		t.Fatal("anchor", a, s.viewport)
	}
	if b := locate(1, 0); b.X-a.X != 10/s.scale {
		t.Fatal("movement", a, b)
	}
	if b := locate(-9, -11); b.X != s.viewport.Safe.X || b.Y <= 10/s.scale {
		t.Fatal("flip", b, s.viewport)
	}
	if b := locate(11, 0); b.W != 0 {
		t.Fatal("leaked to second output", b)
	}
	if b := locate(0, 0); b != a {
		t.Fatal("stale clip", a, b)
	}
	for range 45 {
		h.BeginInput(h.surface)
	}
	if s.boxes[1].Visible {
		t.Fatal("notice did not expire")
	}
	for _, src := range []string{`button worldAnchor=true`, `notice worldAnchor=true hit=block`} {
		if _, err := uidoc.Parse([]byte(controlSource(src)), "world"); err == nil {
			t.Fatal(src)
		}
	}
}
