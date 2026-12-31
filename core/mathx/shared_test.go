package mathx

import "testing"

func TestRectIntersect(t *testing.T) {
	a := Rect{X: 0, Y: 0, W: 10, H: 10}
	for _, c := range []struct{ b, want Rect }{
		{Rect{X: 4, Y: -5, W: 20, H: 8}, Rect{X: 4, Y: 0, W: 6, H: 3}},
		{a, a},
		{Rect{X: 12, Y: 2, W: 5, H: 5}, Rect{X: 12, Y: 2, W: 0, H: 5}},
	} {
		if got := a.Intersect(c.b); got != c.want {
			t.Errorf("with %v: got %v, want %v", c.b, got, c.want)
		}
	}
}

func TestWrapAngle(t *testing.T) {
	for _, a := range []float32{0, 1, -1, 3, -3, 4, -4, 20, -20} {
		w := WrapAngle(a)
		if w < -Pi || w > Pi || Abs(Sin(w)-Sin(a)) > 1e-4 || Abs(Cos(w)-Cos(a)) > 1e-4 {
			t.Errorf("%v wraps to %v", a, w)
		}
	}
}

func TestRayHitPlane(t *testing.T) {
	r := Ray3{Origin: Vec3{Y: 5}, Dir: Vec3{Y: -1}}
	if d, ok := r.HitPlane(Vec3{Y: 2}, Vec3{Y: 1}); !ok || d != 3 {
		t.Fatalf("distance %v, %v", d, ok)
	}
	if _, ok := r.HitPlane(Vec3{Y: 9}, Vec3{Y: 1}); ok {
		t.Fatal("a plane behind the origin was hit")
	}
	if _, ok := r.HitPlane(Vec3{}, Vec3{X: 1}); ok {
		t.Fatal("a parallel ray hit the plane")
	}
}
