package camera

import (
	"testing"

	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/scene"
)

type shotList []cinematic.Shot

func (l *shotList) Shots() []cinematic.Shot { return *l }
func (l *shotList) Sprite(scene.NodeHandle) (cinematic.Sprite, bool) {
	return cinematic.Sprite{}, false
}

func TestFilmShotKeepsLiveCameraAndOutput(t *testing.T) {
	sc := newScene(t)
	w := engine.NewWorld("film")
	svc := NewService(sc, w)
	main := sc.Create(sc.Root(), "main")
	game := vcam(sc, "Game", mathx.V2(1, 0), 20, 0)
	a := vcam(sc, "A", mathx.V2(5, 0), 1, 0)
	b := vcam(sc, "B", mathx.V2(9, 0), 1, 0)
	other := vcam(sc, "other", mathx.V2(200, 0), 1, 0)
	vc, _ := scene.Get[VirtualCamera2D](sc, other)
	vc.Output = "second"
	sc.Flush()
	sc.UpdateTransforms()
	list := shotList{}
	w.SetView(cinematic.ServiceID, &list)
	add := func(h scene.NodeHandle, k float32) {
		list = append(list, cinematic.Shot{Node: h, Virtual: true, Active: cinematic.On, Weight: k})
	}
	check := func(x float32, want scene.NodeHandle) {
		t.Helper()
		first := frame(svc, main)
		if owner, film := svc.FrameOwner(main); owner != want || film != (want != game) {
			t.Fatalf("owner=%v sequence=%t, want %v", owner, film, want)
		}
		if first.Camera.Position.X != x || svc.Active("") != game || svc.Adjust(main, baseView()).Camera != first.Camera {
			t.Fatal("shot", x, first.Camera, svc.Active(""))
		}
	}
	check(1, game)
	add(a, .5)
	check(3, a)
	add(b, 1)
	add(other, 1)
	check(9, b)
	list = list[1:]
	check(9, b)
	sc.SetPosition(game, mathx.V2(-2, 0))
	sc.Destroy(b)
	sc.Flush()
	sc.UpdateTransforms()
	check(-2, game)
	list = shotList{{Node: main, X: cinematic.Blend{Coverage: 1, Offset: 42}}}
	check(42, main)
	list = nil
	check(-2, game)
}
