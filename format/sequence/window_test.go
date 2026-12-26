package sequence

import (
	"errors"
	"math"
	"testing"

	media "go.akarpov.ru/aego/core/mediatime"
)

func TestWindowEdges(t *testing.T) {
	w := Window{Start: 9, End: 58, In: 5, Loop: 13, Speed: media.Rate{Num: 7, Den: 3}}
	for _, cut := range []media.Tick{10, 11, 12, 28, 57} {
		l, r, err := w.Split(cut)
		if err != nil {
			t.Fatal(err)
		}
		for i := w.Start - 1; i <= w.End+1; i++ {
			x, e1 := l.Sample(i)
			y, e2 := r.Sample(i)
			if i < w.Start || i >= w.End {
				if e1 != ErrOutside || e2 != ErrOutside {
					t.Fatal("outside", i, e1, e2)
				}
				continue
			}
			expected := (5 + (i-9)*7/3) % 13
			if (e1 == nil) == (e2 == nil) || x+y != expected {
				t.Fatalf("position %d split %d got %d %d expected %d", i, cut, x, y, expected)
			}
		}
		if cut == 10 && r.Phase != 1 {
			t.Fatal("lost phase", r)
		}
		reshaped, err := r.Stretch(r.End + 9)
		if err != nil {
			t.Fatal(err)
		}
		for _, ends := range [][2]media.Tick{{r.Start, reshaped.Start}, {r.End, reshaped.End}} {
			a, b, e1 := r.boundary(ends[0])
			x, y, e2 := reshaped.boundary(ends[1])
			if a != x || uint64(b)*uint64(reshaped.Speed.Den) != uint64(y)*uint64(r.Speed.Den) || e1 != nil || e2 != nil {
				t.Fatal(r, reshaped, a, b, x, y, e1, e2)
			}
		}
	}
	if moved, err := w.Move(20); err != nil || moved.In != 5 || moved.Start != 29 || moved.End != 78 {
		t.Fatal(moved, err)
	}
	if slipped, err := w.Slip(4); err != nil || slipped.In != 9 || slipped.Start != 9 || slipped.End != 58 {
		t.Fatal(slipped, err)
	}
	if v, err := w.Move(math.MaxInt64); err == nil || v != w {
		t.Fatal(v, err)
	}
	if v, err := w.Slip(-6); err == nil || v != w {
		t.Fatal(v, err)
	}
	if v, err := w.Stretch(math.MaxInt64); err == nil || v != w {
		t.Fatal(v, err)
	}
	if _, _, err := w.Split(w.End); err == nil {
		t.Fatal("empty tail")
	}
	w.End = math.MaxInt64
	if !errors.Is(w.Valid(), media.ErrOverflow) {
		t.Fatal(w.Valid())
	}
	w.Speed = media.Rate{Num: math.MaxUint32 - 1, Den: math.MaxUint32}
	if err := w.Valid(); err != nil {
		t.Fatal(err)
	}
}

func TestWindowAbsoluteFrameAndSample(t *testing.T) {
	for _, n := range []uint32{24, 30, 60, 24000, 30000} {
		fps := media.Rate{Num: n, Den: 1}
		if n >= 24000 {
			fps.Den = 1001
		}
		w := Window{End: media.Second * 36000, Speed: media.Rate{Num: 1, Den: 1}}
		for _, i := range []int64{0, 1, 2, 108000, 800000} {
			at, err := fps.At(i)
			if err != nil {
				t.Fatal(err)
			}
			sample, err := w.Sample(at)
			if err != nil || sample != media.Second*media.Tick(fps.Den)*media.Tick(i)/media.Tick(fps.Num) {
				t.Fatal(n, i, sample, at, err)
			}
		}
	}
}
