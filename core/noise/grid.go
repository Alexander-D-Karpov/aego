package noise

import "context"

const MaxSamples = 1024 * 1024

// Grid is a unit-spaced row-major rectangle; Center selects cell centers instead of vertices.
type Grid struct {
	X, Y          int64
	Width, Height int
	Center        bool
}

func (g Grid) shape() (n int, local float64, err error) {
	if g.Width <= 0 || g.Height <= 0 || g.Width > MaxSamples/g.Height {
		return 0, 0, ErrSize
	}
	if g.X < -MaxCell || g.Y < -MaxCell || g.X > MaxCell-int64(g.Width-1) || g.Y > MaxCell-int64(g.Height-1) {
		return 0, 0, ErrCoordinates
	}
	if g.Center {
		local = .5
	}
	return g.Width * g.Height, local, nil
}

// ValidateGrid checks both ends of every transformed axis before a consumer
// starts a tiled or time-sliced fill. Depth is used only for a 3D sampler.
func (s *Sampler) ValidateGrid(g Grid, depth Axis) error {
	_, local, err := g.shape()
	if err != nil {
		return err
	}
	var z float64
	if s.config.Dimensions == D3 {
		var ok bool
		if z, ok = depth.position(); !ok {
			return ErrCoordinates
		}
	}
	return s.validateCorners(g, local, s.config.Dimensions, z)
}

func (s *Sampler) validateCorners(g Grid, local float64, d Dimensions, z float64) error {
	// Each transformed axis is monotonic, so opposite corners bound every octave.
	if _, err := s.samplePosition(d, float64(g.X)+local, float64(g.Y)+local, z); err != nil {
		return err
	}
	_, err := s.samplePosition(d, float64(g.X+int64(g.Width-1))+local, float64(g.Y+int64(g.Height-1))+local, z)
	return err
}

// Fill2D validates the whole grid before writing; cancellation may leave a partial caller-owned result.
func (s *Sampler) Fill2D(ctx context.Context, dst []float32, g Grid) error {
	return s.fill(ctx, dst, g, D2, 0)
}

// FillSlice3D is Fill2D's contract for a fixed Z coordinate of a 3D sampler.
func (s *Sampler) FillSlice3D(ctx context.Context, dst []float32, g Grid, z Axis) error {
	p, ok := z.position()
	if !ok {
		return ErrCoordinates
	}
	return s.fill(ctx, dst, g, D3, p)
}

func (s *Sampler) fill(ctx context.Context, dst []float32, g Grid, d Dimensions, z float64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	n, local, err := g.shape()
	if err != nil {
		return err
	}
	if len(dst) < n {
		return ErrSize
	}
	if err := s.validateCorners(g, local, d, z); err != nil {
		return err
	}
	for i := range n {
		if i%64 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		x, y := g.X+int64(i%g.Width), g.Y+int64(i/g.Width)
		v, err := s.samplePosition(d, float64(x)+local, float64(y)+local, z)
		if err != nil {
			return err
		}
		dst[i] = v
	}
	return ctx.Err()
}
