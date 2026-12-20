package mediatime

import (
	"math"
	"math/big"
	"testing"
)

func TestBoundaries(t *testing.T) {
	for _, r := range []Rate{{44100, 1}, {48000, 1}, {96000, 1}, {60, 1}, {24000, 1001}, {30000, 1001}, {60000, 1001}, {25, 1}, {90000, 1}, {119, 3}} {
		for _, i := range []int64{-3029903, -1, 0, 1, 23, 8888888888} {
			tick, err := r.At(i)
			got, e := r.Nearest(tick)
			if err != nil || e != nil || got != i {
				t.Fatalf("%+v frame %d: %d => %d (%v/%v)", r, i, tick, got, err, e)
			}
		}
		at, e := r.At(60 * 60 * int64(r.Num))
		if e != nil || at != Second*3600*Tick(r.Den) {
			t.Fatal(r, at, e)
		}
	}
	for _, r := range []Rate{{}, {0, 1}, {1, 0}} {
		if _, e := r.Snap(0); e != ErrRate {
			t.Fatal(r, e)
		}
	}
	for _, d := range []Tick{-1, 1} {
		at := Tick(math.MaxInt64)
		if d < 0 {
			at = math.MinInt64
		}
		if _, err := at.Add(d); err != ErrOverflow {
			t.Fatal(at, d, err)
		}
	}
}

func TestRescaleExact(t *testing.T) {
	values := []int64{0, 1, 2, 3, 4, 5, 1001, 30000, 70560000, 1<<53 + 1, math.MaxInt64 - 1, math.MaxInt64}
	for _, v := range append(values, int64(math.MinInt64)) {
		for _, x := range []int64{v, -v} {
			for _, p := range values[1:] {
				for _, q := range values[1:] {
					got, err := Rescale(x, p, q)
					n := new(big.Int).Mul(big.NewInt(x), big.NewInt(p))
					n.Abs(n).Add(n, big.NewInt(q/2)).Quo(n, big.NewInt(q))
					if x < 0 {
						n.Neg(n)
					}
					if n.IsInt64() {
						if err != nil || got != n.Int64() {
							t.Fatalf("%d * %d / %d got %d %v want %s", x, p, q, got, err, n)
						}
					} else if err != ErrOverflow {
						t.Fatalf("%d * %d / %d accepted %d %v", x, p, q, got, err)
					}
				}
			}
		}
	}
}
