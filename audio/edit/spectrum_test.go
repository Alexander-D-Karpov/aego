package audioedit

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
)

type sampleTones struct {
	min, max int64
	cancel   context.CancelFunc
}

func (r *sampleTones) ReadFrames(ctx context.Context, start int64, count int) ([]float32, error) {
	r.min = min(r.min, start)
	r.max = max(r.max, start+int64(count))
	if r.cancel != nil {
		r.cancel()
	}
	a := make([]float32, count*2)
	for i := range count {
		t := 2 * math.Pi * float64(int64(i)+start) / 48000
		a[2*i] = float32(math.Sin(750 * t))
		a[2*i+1] = float32(.25 * math.Sin(3000*t))
	}
	return a, nil
}

func TestSpectrumFrequenciesChannelsDBAndVisibleBounds(t *testing.T) {
	d, _ := New(kernelSource(48000*110, 2))
	region := Range{48000 * 100, 48000 * 102}
	r := &sampleTones{min: math.MaxInt64}
	for _, size := range []int{256, 1024, 4096} {
		s, err := Spectrum(t.Context(), r, d, region, size, 64)
		if err != nil {
			t.Fatal(err)
		}
		if r.min < region.Start || r.max > region.End || s.Center(0) <= region.Start || s.Center(63) >= region.End {
			t.Fatal(r, s.Center(0))
		}
		for ch, freq := range []int{750, 3000} {
			for col := range s.Columns {
				bins := s.Column(ch, col)
				peak := slices.Max(bins)
				if f := slices.Index(bins, peak) * s.Rate / size; f != freq || math.Abs(float64(peak)+12.0412*float64(ch)) > .05 {
					t.Fatalf("%d Hz / %v dB channel %d at %d", f, peak, ch, col)
				}
			}
		}
	}
	d.Operations = []Operation{{Kind: Silence, Region: region}}
	s, err := Spectrum(t.Context(), r, d, region, 256, 32)
	if err != nil || slices.Max(s.DB) != MinDB {
		t.Fatal("silence", err)
	}
}

func TestSpectrumRejectsBadRequestsAndCancellation(t *testing.T) {
	d, _ := New(kernelSource(1200000, 2))
	for _, p := range [][2]int{{0, 10}, {256, 0}, {4096, 257}, {4097, 1}, {1000, 4}} {
		if s, err := Spectrum(t.Context(), &sampleTones{}, d, d.Trim, p[0], p[1]); s != nil || err == nil {
			t.Fatal(p)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if s, err := Spectrum(ctx, &sampleTones{cancel: cancel}, d, d.Trim, 1024, 160); s != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
