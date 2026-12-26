package camera

import (
	"testing"

	lp "go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene"
)

type splitSession struct {
	layout string
	slots  [2]lp.Seat
}

func (*splitSession) Players() int         { return 2 }
func (s *splitSession) Layout() string     { return s.layout }
func (*splitSession) SessionOwner() int    { return 0 }
func (s *splitSession) Seat(p int) lp.Seat { return s.slots[p] }
func (s *splitSession) Output(p, w, h int) mathx.Rect {
	a, _ := lp.Divide(s.layout, 3, w, h, lp.Viewports{})
	return a[p]
}

func TestSharedAndSplitFrame(t *testing.T) {
	sc := newScene(t)
	w := engine.NewWorld("co-op")
	l := &splitSession{layout: "shared"}
	w.SetView(lp.ServiceID, lp.Session(l))
	svc := NewService(sc, w)
	main := sc.Create(sc.Root(), "Shared")
	var actors, cam [2]scene.NodeHandle
	for i, name := range []string{"seat0", "seat1"} {
		actors[i] = sc.Create(sc.Root(), "Actor")
		cam[i] = sc.Create(sc.Root(), name)
		scene.Add[CameraBrain2D](sc, cam[i]).Output = name
		l.slots[i] = lp.Seat{Actor: sc.ID(actors[i]), Status: lp.Ready}
	}
	sc.Flush()
	if !svc.LocalViews() || !svc.FramePlayers(8, 40, 2) || svc.FramePlayers(9, 1, 0) {
		t.Fatal("framing options")
	}
	prepare := func() { sc.UpdateTransforms(); svc.Update(step, step); svc.BeginViews(3) }
	sample := func(cam scene.NodeHandle, want bool) view.View {
		t.Helper()
		v := view.View{ID: view.ID{Node: sc.ID(cam)}, Viewport: mathx.Rect{W: 1281, H: 721}, TargetW: 1281, TargetH: 721, Camera: view.Camera2D{Zoom: 32}}
		v, ok := svc.Place(cam, v, 1281, 721)
		if ok != want {
			t.Fatalf("place %v, want %v", v.ID, want)
		}
		if !want {
			return view.View{}
		}
		return svc.Adjust(cam, v)
	}
	sc.SetPosition(actors[0], mathx.Vec2{X: -1})
	sc.SetPosition(actors[1], mathx.Vec2{X: 3})
	prepare()
	if v := sample(main, true); v.Camera.Zoom != 40 || v.Camera.Position.X != 1 {
		t.Fatal(v.Camera)
	}
	sample(cam[0], false)
	sc.SetPosition(actors[0], mathx.Vec2{X: -250})
	prepare()
	if v := sample(main, true); v.Camera.Zoom != 8 {
		t.Fatal(v.Camera)
	}
	l.layout = "auto"
	prepare()
	sample(main, false)
	a, b := sample(cam[0], true), sample(cam[1], true)
	if a.OutputID == b.OutputID || b.Viewport.X != 640 || a.Viewport.W != 640 || b.Viewport.W != 641 || a.Camera.Position.X != -250 || b.Camera.Position.X != 3 {
		t.Fatal(a, b)
	}
	if _, ok := svc.View(""); ok {
		t.Fatal("hidden output")
	}
	if _, ok := svc.ScreenToWorldOn("seat0", mathx.Vec2{X: 640, Y: 15}); ok {
		t.Fatal("wrong seam owner")
	}
	svc.Shake("seat0", 1)
	prepare()
	shaken, stable := sample(cam[0], true), sample(cam[1], true)
	if b.Camera != stable.Camera || shaken.Camera == a.Camera {
		t.Fatal("shake crossed outputs or had no effect", shaken.Camera, a.Camera)
	}
	x := mathx.Vec2{X: -252.5, Y: 1.5}
	pos, ok := svc.WorldToScreenOn("seat0", x)
	at, hit := svc.ScreenToWorldOn("seat0", pos)
	if !ok || !hit || at.Sub(x).Len() > 0.0001 {
		t.Fatal(x, pos, at)
	}
	prepare()
	svc.BeginViews(1)
	sample(main, true)
	sample(cam[0], false)
	sc.Destroy(actors[0])
	sc.Flush()
	l.layout = "shared"
	prepare()
	if v := sample(main, true); v.Camera.Position.X != 3 || v.Camera.Zoom != 40 {
		t.Fatal(v.Camera)
	}
}
