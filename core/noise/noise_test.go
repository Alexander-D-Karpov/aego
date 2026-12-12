package noise

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strconv"
	"sync"
	"testing"
)

func TestPerlinV1(t *testing.T) {
	for _, tc := range []struct {
		seed    int64
		x, y, z float64
		want    uint32
	}{
		{0, -.2, .75, 0, 0xbe13beb6},
		{-1, 1.25, -3.75, 0, 0x3d6d9180},
		{9007199254740993, 1.25, -3.75, 0, 0xbe2a1ba0},
		{math.MinInt64, -.2, .75, 3.125, 0x3c33beb8},
		{math.MaxInt64, 2147483647.5, -2147483647, 3.125, 0xbe252300},
		{1, -.2, .75, 3.125, 0x3e45dc4e},
	} {
		var got float32
		var err error
		if tc.z == 0 {
			got, err = Perlin2(tc.seed, tc.x, tc.y)
		} else {
			got, err = Perlin3(tc.seed, tc.x, tc.y, tc.z)
		}
		if err != nil || math.Float32bits(got) != tc.want {
			t.Errorf("seed %d: got %08x, %v; want %08x", tc.seed, math.Float32bits(got), err, tc.want)
		}
	}
	for x := -8; x <= 8; x++ {
		v, _ := Perlin2(-13, float64(x), -7)
		w, _ := Perlin3(-13, float64(x), -7, 3)
		if v != 0 || w != 0 {
			t.Fatal("nonzero lattice vertex")
		}
		for _, seed := range []int64{0, math.MinInt64, math.MaxInt64} {
			a, b := float64(x)-1e-5, float64(x)+1e-5
			lo, _ := Perlin2(seed, a, .33)
			hi, _ := Perlin2(seed, b, .33)
			lo3, _ := Perlin3(seed, a, .33, -.7)
			hi3, _ := Perlin3(seed, b, .33, -.7)
			if math.Abs(float64(lo-hi)) > 1e-4 || math.Abs(float64(lo3-hi3)) > 1e-4 {
				t.Fatalf("seam around %d", x)
			}
		}
	}
	a, _ := Perlin2(0, -.2, .75)
	b, _ := Perlin2(0, 255.8, .75)
	if a == b {
		t.Fatal("unexpected period of 256 lattice cells")
	}
	low, _ := Perlin2(1, 1.25, -3.75)
	high, _ := Perlin2(9007199254740993, 1.25, -3.75)
	if low == high {
		t.Fatal("high seed bit ignored")
	}
}

func TestProfileV1(t *testing.T) {
	c := Default()
	c.Seed = math.MinInt64
	c.Frequency = .125
	c.Fractal = None
	single, err := Prepare(c)
	if err != nil {
		t.Fatal(err)
	}
	c.Fractal, c.Octaves = FBM, 1
	one, _ := Prepare(c)
	c.Octaves, c.Gain = 16, 0
	zero, _ := Prepare(c)
	c.Gain = 1
	multi, err := Prepare(c)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2000 {
		x, y := float64(i)*.731-752, float64(i)*.053-37
		a, _ := single.Sample2(x, y)
		b, _ := one.Sample2(x, y)
		d, _ := zero.Sample2(x, y)
		if math.Float32bits(a) != math.Float32bits(b) || math.Float32bits(a) != math.Float32bits(d) {
			t.Fatalf("first-layer mismatch at %v,%v", x, y)
		}
		v, err := multi.Sample2(x, y)
		if err != nil || !(v >= -1 && v <= 1) {
			t.Fatalf("invalid fBM output %v: %v", v, err)
		}
	}
	if single.Identity() != one.Identity() || one.Identity() != zero.Identity() || zero.Identity() == multi.Identity() {
		t.Fatal("effective profile identity mismatch")
	}
	if _, err := multi.Sample3(1, 2, 3); !errors.Is(err, ErrDimensions) {
		t.Fatal(err)
	}
	if _, err := multi.SampleCell2(Axis{MaxCell, .5}, Axis{}); !errors.Is(err, ErrCoordinates) {
		t.Fatalf("last octave exceeds range: %v", err)
	}
	if _, err := single.SampleCell2(Axis{MaxCell, .5}, Axis{}); err != nil {
		t.Fatal(err)
	}
	if _, err := single.SampleCell2(Axis{MaxCell + 1, 0}, Axis{}); !errors.Is(err, ErrCoordinates) {
		t.Fatal(err)
	}
	if _, err := single.SampleCell2(Axis{-1, 1}, Axis{}); !errors.Is(err, ErrCoordinates) {
		t.Fatal(err)
	}
	if _, err := single.Sample2(math.NaN(), 0); !errors.Is(err, ErrCoordinates) {
		t.Fatal(err)
	}
	c.AlgorithmVersion++
	if _, err := Prepare(c); !errors.Is(err, ErrVersion) {
		t.Fatal(err)
	}
	c = Default()
	c.Frequency = float32(math.Inf(1))
	if _, err := Prepare(c); !errors.Is(err, ErrParameters) {
		t.Fatal(err)
	}
}

func TestGridMatchesChunksAndScalar(t *testing.T) {
	ctx := context.Background()
	c := Default()
	c.Dimensions = D3
	c.Seed = -(1 << 53) - 17
	s, err := Prepare(c)
	if err != nil {
		t.Fatal(err)
	}
	z := Axis{-5, .125}
	for _, center := range []bool{false, true} {
		g := Grid{X: -35, Y: -23, Width: 65, Height: 41, Center: center}
		want := make([]float32, g.Width*g.Height)
		if err := s.FillSlice3D(ctx, want, g, z); err != nil {
			t.Fatal(err)
		}
		for _, stride := range []int{7, 16, 32} {
			var wg sync.WaitGroup
			for x := g.Width - 1; x >= 0; x -= stride {
				off := max(0, x-stride+1)
				part := Grid{X: g.X + int64(off), Y: g.Y, Width: min(g.Width-off, x-off+2), Height: g.Height, Center: center}
				wg.Go(func() {
					chunk := make([]float32, part.Width*part.Height)
					if err := s.FillSlice3D(ctx, chunk, part, z); err != nil {
						t.Error(err)
						return
					}
					for row := range g.Height {
						a := chunk[row*part.Width:][:part.Width]
						b := want[row*g.Width+off:][:part.Width]
						for i := range a {
							if math.Float32bits(a[i]) != math.Float32bits(b[i]) {
								t.Errorf("chunk mismatch at %d,%d", off+i, row)
								return
							}
						}
					}
				})
			}
			wg.Wait()
		}
		fraction := 0.
		if center {
			fraction = .5
		}
		for i, v := range want {
			got, err := s.SampleCell3(Axis{g.X + int64(i%g.Width), fraction}, Axis{g.Y + int64(i/g.Width), fraction}, z)
			if err != nil || math.Float32bits(got) != math.Float32bits(v) {
				t.Fatalf("scalar mismatch at %d: %v", i, err)
			}
		}
	}
}

func TestLastCellRoundedPosition(t *testing.T) {
	c := Default()
	c.Fractal = None
	c.Frequency = .125
	last := Axis{MaxCell, math.Nextafter(1, 0)}
	other := Axis{1, .25}
	s, _ := Prepare(c)
	want, _ := Perlin2(c.Seed, 1<<28, 1.25*.125)
	got, err := s.SampleCell2(last, other)
	if err != nil || got != want {
		t.Fatalf("last cell: got %v, %v; want %v", got, err, want)
	}
	if _, err := s.Sample2(1<<31, 1.25); !errors.Is(err, ErrCoordinates) {
		t.Fatalf("out-of-range scalar: %v", err)
	}
	c.Dimensions = D3
	s, _ = Prepare(c)
	z, err := s.SampleCell3(other, other, last)
	want, _ = Perlin3(c.Seed, 1.25*.125, 1.25*.125, 1<<28)
	if err != nil || z != want {
		t.Fatalf("last slice: got %v, %v; want %v", z, err, want)
	}
	var dst [1]float32
	want, _ = Perlin3(c.Seed, .0625, .0625, 1<<28)
	if err := s.FillSlice3D(t.Context(), dst[:], Grid{Width: 1, Height: 1, Center: true}, last); err != nil || dst[0] != want {
		t.Fatalf("last slice batch: got %v, %v; want %v", dst[0], err, want)
	}
	c.Frequency = 1
	s, _ = Prepare(c)
	if _, err := s.SampleCell3(other, other, last); !errors.Is(err, ErrCoordinates) {
		t.Fatalf("out-of-range effective coordinate: %v", err)
	}
}

func TestFillPreflightAndCancel(t *testing.T) {
	c := Default()
	c.Frequency = 1
	c.Fractal = None
	s, _ := Prepare(c)
	buf := []float32{2, 3}
	ctx := context.Background()
	for _, tc := range []struct {
		g    Grid
		want error
	}{
		{Grid{Width: math.MaxInt, Height: math.MaxInt}, ErrSize},
		{Grid{X: math.MaxInt64, Width: 2, Height: 1}, ErrCoordinates},
		{Grid{X: MaxCell, Width: 2, Height: 1}, ErrCoordinates},
		{Grid{Width: 3, Height: 1}, ErrSize},
	} {
		if err := s.Fill2D(ctx, buf, tc.g); !errors.Is(err, tc.want) {
			t.Fatalf("got %v, want %v", err, tc.want)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.Fill2D(cancelled, buf, Grid{Width: 2, Height: 1}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(buf, []float32{2, 3}) {
		t.Fatal("preflight changed caller buffer")
	}
}

func TestPointAllocations(t *testing.T) {
	s, _ := Prepare(Default())
	if n := testing.AllocsPerRun(100, func() { _, _ = s.Sample2(12345.5, -.25) }); n != 0 {
		t.Fatalf("allocations: %v", n)
	}
}

func BenchmarkSampling(b *testing.B) {
	for _, d := range []Dimensions{D2, D3} {
		for _, octaves := range []int32{1, 4, 16} {
			b.Run(strconv.Itoa(int(d))+"D/"+strconv.Itoa(int(octaves)), func(b *testing.B) {
				c := Default()
				c.Dimensions, c.Octaves = d, octaves
				s, _ := Prepare(c)
				b.ReportAllocs()
				for b.Loop() {
					if d == D2 {
						_, _ = s.Sample2(12.5, -66.25)
					} else {
						_, _ = s.Sample3(12.5, -66.25, 7)
					}
				}
			})
		}
	}
}

func BenchmarkFill256(b *testing.B) {
	s, _ := Prepare(Default())
	dst := make([]float32, 256*256)
	g := Grid{X: -128, Y: -128, Width: 256, Height: 256, Center: true}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if err := s.Fill2D(ctx, dst, g); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPrepare(b *testing.B) {
	c := Default()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Prepare(c); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPerlin2(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Perlin2(-1, 12.5, -66.25); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPerlin3(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Perlin3(-1, 12.5, -66.25, .75); err != nil {
			b.Fatal(err)
		}
	}
}
