package sdk

import "go.akarpov.ru/aego/core/noise"

type (
	NoiseProfile  = noise.Config
	NoiseSampler  = noise.Sampler
	NoiseAxis     = noise.Axis
	NoiseGrid     = noise.Grid
	NoiseIdentity = noise.Identity
)

const (
	Noise2D     = noise.D2
	Noise3D     = noise.D3
	NoiseNone   = noise.None
	NoiseFBM    = noise.FBM
	NoiseSigned = noise.Signed
	NoiseUnit   = noise.Unit
)

func DefaultNoiseProfile() NoiseProfile                       { return noise.Default() }
func PrepareNoise(profile NoiseProfile) (NoiseSampler, error) { return noise.Prepare(profile) }
func Perlin2(seed int64, x, y float64) (float32, error)       { return noise.Perlin2(seed, x, y) }
func Perlin3(seed int64, x, y, z float64) (float32, error)    { return noise.Perlin3(seed, x, y, z) }
