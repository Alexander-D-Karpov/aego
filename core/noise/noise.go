// Package noise samples deterministic, versioned CPU gradient fields without world state.
package noise

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"

	"aego/core/mathx"
)

type Algorithm uint8
type Dimensions uint8
type Fractal uint8
type OutputRange uint8

const (
	Perlin Algorithm = iota
)

const (
	D2          Dimensions  = 2
	D3          Dimensions  = 3
	None        Fractal     = 0
	FBM         Fractal     = 1
	Signed      OutputRange = 0
	Unit        OutputRange = 1
	Version                 = 1
	AlgorithmID             = "aego.perlin.hash"
	MaxCell                 = 1<<31 - 1
	MaxOctaves              = 16
)

var (
	ErrParameters  = errors.New("noise: invalid algorithm or profile parameters")
	ErrVersion     = errors.New("noise: unsupported algorithm version")
	ErrDimensions  = errors.New("noise: incompatible dimensions")
	ErrCoordinates = errors.New("noise: coordinate outside the supported range")
	ErrSize        = errors.New("noise: invalid grid size or buffer budget")
)

type Config struct {
	Algorithm        Algorithm   `aego:"algorithm"`
	AlgorithmVersion int32       `aego:"algorithmVersion"`
	Dimensions       Dimensions  `aego:"dimensions"`
	Seed             int64       `aego:"seed"`
	Frequency        float32     `aego:"frequency"`
	Offset           mathx.Vec3  `aego:"offset"`
	Fractal          Fractal     `aego:"fractal"`
	Octaves          int32       `aego:"octaves,min=1,max=16"`
	Lacunarity       float32     `aego:"lacunarity"`
	Gain             float32     `aego:"gain,min=0,max=1"`
	OutputRange      OutputRange `aego:"outputRange"`
}

func Default() Config {
	return Config{AlgorithmVersion: Version, Dimensions: D2, Frequency: .025, Fractal: FBM, Octaves: 4, Lacunarity: 2, Gain: .5}
}

type Axis struct {
	Cell  int64
	Local float64
}

type octave struct {
	seed             uint64
	scale, amplitude float64
}

// Sampler is a value snapshot; it may be shared between workers after Prepare.
type Sampler struct {
	config       Config
	layers       [MaxOctaves]octave
	count        int
	amplitudeSum float64
}

type Identity struct {
	Algorithm   string
	Version     int32
	Seed        int64
	Fingerprint [32]byte
}

func Prepare(c Config) (Sampler, error) {
	if c.AlgorithmVersion != Version {
		return Sampler{}, ErrVersion
	}
	if c.Dimensions != D2 && c.Dimensions != D3 {
		return Sampler{}, ErrDimensions
	}
	if c.Algorithm != Perlin || c.Fractal > FBM || c.OutputRange > Unit || c.Octaves < 1 || c.Octaves > MaxOctaves ||
		!positive(float64(c.Frequency)) || !positive(float64(c.Lacunarity)) || !(c.Gain >= 0 && c.Gain <= 1) {
		return Sampler{}, ErrParameters
	}
	if !coordinate(float64(c.Offset.X)) || !coordinate(float64(c.Offset.Y)) || !coordinate(float64(c.Offset.Z)) {
		return Sampler{}, ErrCoordinates
	}
	s := Sampler{config: c, count: 1}
	if c.Fractal == FBM && c.Gain != 0 {
		s.count = int(c.Octaves)
	}
	scale, amp := 1.0, 1.0
	for i := range s.count {
		if math.IsInf(scale, 0) {
			return Sampler{}, ErrCoordinates
		}
		seed := uint64(c.Seed)
		if i != 0 {
			seed = mix(seed + uint64(i)*0x9e3779b97f4a7c15)
		}
		s.layers[i] = octave{seed, scale, amp}
		s.amplitudeSum += amp
		scale = float64(scale * float64(c.Lacunarity))
		amp = float64(amp * float64(c.Gain))
	}
	return s, nil
}

func (s *Sampler) Identity() Identity {
	c := s.config
	if s.count == 0 {
		return Identity{}
	}
	var b [28]byte
	b[0], b[1], b[2], b[3] = byte(c.Algorithm), byte(c.AlgorithmVersion), byte(c.Dimensions), byte(c.OutputRange)
	binary.LittleEndian.PutUint64(b[4:12], uint64(c.Seed))
	for i, v := range [4]float32{c.Frequency, c.Offset.X, c.Offset.Y, c.Offset.Z} {
		if v != 0 && (i != 3 || c.Dimensions == D3) {
			binary.LittleEndian.PutUint32(b[12+i*4:], math.Float32bits(v))
		}
	}
	h := sha256.New()
	_, _ = h.Write(b[:])
	if s.count > 1 {
		b[0] = byte(s.count)
		binary.LittleEndian.PutUint32(b[1:5], math.Float32bits(c.Lacunarity))
		binary.LittleEndian.PutUint32(b[5:9], math.Float32bits(c.Gain))
		_, _ = h.Write(b[:9])
	}
	var fingerprint [32]byte
	h.Sum(fingerprint[:0])
	return Identity{AlgorithmID, c.AlgorithmVersion, c.Seed, fingerprint}
}

func positive(x float64) bool   { return x > 0 && !math.IsInf(x, 0) }
func coordinate(x float64) bool { return x > -1<<31 && x < 1<<31 }

func source(x float64) bool { return x >= -MaxCell && x < 1<<31 }

func (a Axis) position() (float64, bool) {
	return float64(a.Cell) + a.Local, a.Cell >= -MaxCell && a.Cell <= MaxCell && a.Local >= 0 && a.Local < 1
}

func Perlin2(seed int64, x, y float64) (float32, error) {
	if !source(x) || !source(y) {
		return 0, ErrCoordinates
	}
	return float32(perlin2(uint64(seed), x, y)), nil
}

func Perlin3(seed int64, x, y, z float64) (float32, error) {
	if !source(x) || !source(y) || !source(z) {
		return 0, ErrCoordinates
	}
	return float32(perlin3(uint64(seed), x, y, z)), nil
}

func (s *Sampler) Sample2(x, y float64) (float32, error)    { return s.sample(D2, x, y, 0) }
func (s *Sampler) Sample3(x, y, z float64) (float32, error) { return s.sample(D3, x, y, z) }

func (s *Sampler) SampleCell2(x, y Axis) (float32, error) {
	px, okX := x.position()
	py, okY := y.position()
	if !okX || !okY {
		return 0, ErrCoordinates
	}
	return s.samplePosition(D2, px, py, 0)
}

func (s *Sampler) SampleCell3(x, y, z Axis) (float32, error) {
	px, okX := x.position()
	py, okY := y.position()
	pz, okZ := z.position()
	if !okX || !okY || !okZ {
		return 0, ErrCoordinates
	}
	return s.samplePosition(D3, px, py, pz)
}

func (s *Sampler) axis(p float64, offset float32) (float64, bool) {
	q := float64(float64(p+float64(offset)) * float64(s.config.Frequency))
	return q, coordinate(q)
}

func (s *Sampler) sample(d Dimensions, x, y, z float64) (float32, error) {
	if !source(x) || !source(y) || !source(z) {
		return 0, ErrCoordinates
	}
	return s.samplePosition(d, x, y, z)
}

// Cell indices and fractions are validated separately before rounding their sum.
// At MaxCell a valid fraction close to one can round the position up to 2^31.
func (s *Sampler) samplePosition(d Dimensions, x, y, z float64) (float32, error) {
	if s.count == 0 || s.config.Dimensions != d {
		return 0, ErrDimensions
	}
	x, okX := s.axis(x, s.config.Offset.X)
	y, okY := s.axis(y, s.config.Offset.Y)
	if !okX || !okY {
		return 0, ErrCoordinates
	}
	if d == D3 {
		var ok bool
		z, ok = s.axis(z, s.config.Offset.Z)
		if !ok {
			return 0, ErrCoordinates
		}
	}
	var sum float64
	for _, o := range s.layers[:s.count] {
		qx, qy, qz := float64(x*o.scale), float64(y*o.scale), float64(z*o.scale)
		if !coordinate(qx) || !coordinate(qy) || !coordinate(qz) {
			return 0, ErrCoordinates
		}
		var n float64
		if d == D2 {
			n = perlin2(o.seed, qx, qy)
		} else {
			n = perlin3(o.seed, qx, qy, qz)
		}
		sum = float64(sum + float64(n*o.amplitude))
	}
	n := sum / s.amplitudeSum
	if s.config.OutputRange == Unit {
		n = .5 + float64(.5*n)
	}
	return float32(n), nil
}

// DeriveSeed separates stable generator and field identities without including the chunk coordinate.
func DeriveSeed(world int64, generator, field uint64, version uint32) int64 {
	return int64(mix(mix(mix(uint64(world)^0xdb4f0b9175ae2165)^generator) ^ field ^ mix(uint64(version))))
}
