package audioedit

import (
	"context"
	"errors"
	"math"
	"math/bits"
	"math/cmplx"
)

// Spectrogram stores one-sided Hann-window amplitudes in dBFS, indexed by channel, time and frequency.
type Spectrogram struct {
	Region                        Range
	Rate, Channels, Size, Columns int
	DB                            []float32
}

const MinDB float32 = -120

func (s *Spectrogram) Bins() int { return s.Size/2 + 1 }
func (s *Spectrogram) Column(ch, col int) []float32 {
	if ch < 0 || ch >= s.Channels || col < 0 || col >= s.Columns {
		return nil
	}
	n := s.Bins()
	i := (ch*s.Columns + col) * n
	return s.DB[i : i+n : i+n]
}

func (s *Spectrogram) Center(col int) int64 {
	n := int64(2*col + 1)
	d := int64(2 * s.Columns)
	return s.Region.Start + s.Region.Length()/d*n + s.Region.Length()%d*n/d
}

// Spectrum reads only windows inside the visible region, padding short windows with silence.
func Spectrum(ctx context.Context, r Reader, doc Document, region Range, size, columns int) (*Spectrogram, error) {
	if err := validateAudioRange(ctx, r, doc, region); err != nil {
		return nil, err
	}
	if columns < 1 || columns > 256 || size < 128 || size > 4096 || size&(size-1) != 0 || doc.Source.Channels > 2 {
		return nil, errors.New("invalid spectrogram dimensions")
	}
	doc = doc.Clone()
	s := &Spectrogram{Region: region, Rate: doc.Source.SampleRate, Channels: doc.Source.Channels, Size: size, Columns: columns}
	s.DB = make([]float32, s.Channels*s.Columns*s.Bins())
	work := make([]complex128, size)
	roots := make([]complex128, size/2)
	window := make([]float64, size)
	order := make([]int, size)
	for i := range size {
		angle := 2 * math.Pi * float64(i) / float64(size)
		window[i] = .5 - .5*math.Cos(angle)
		if i < len(roots) {
			roots[i] = cmplx.Rect(1, -angle)
		}
		order[i] = int(bits.Reverse32(uint32(i)) >> (32 - bits.TrailingZeros32(uint32(size))))
	}
	var cache []float32
	var last Range
	for col := range columns {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		center := s.Center(col)
		start := center - int64(size/2)
		span := Range{max(start, region.Start), min(start+int64(size), region.End)}
		if span.Start < last.Start || span.End > last.End {
			last = Range{span.Start, min(region.End, span.Start+int64(size)*4)}
			var err error
			cache, err = RenderWindow(ctx, r, doc, last, size*4)
			if err != nil {
				return nil, err
			}
		}
		for ch := range s.Channels {
			clear(work)
			var weight float64
			for f := span.Start; f < span.End; f++ {
				idx := int(f - start)
				a := window[idx]
				weight += a
				work[order[idx]] = complex(a*float64(cache[int(f-last.Start)*s.Channels+ch]), 0)
			}
			for width := 2; width <= size; width *= 2 {
				half := width / 2
				for base := 0; base < size; base += width {
					for i := range half {
						j := base + i
						a, b := work[j], work[j+half]*roots[i*(size/width)]
						work[j], work[j+half] = a+b, a-b
					}
				}
			}
			bins := s.Column(ch, col)
			for k := range bins {
				amp := cmplx.Abs(work[k]) / weight
				if k != 0 && k != size/2 {
					amp *= 2
				}
				bins[k] = float32(20 * math.Log10(max(amp, 1e-6)))
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s, nil
}
