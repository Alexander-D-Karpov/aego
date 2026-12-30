# Noise profiles

Sample a deterministic 2D field or a slice of 3D noise. A profile stores the seed, frequency, offsets and fractal settings in an editable data asset.

[`noise.Module{}`](module.go) registers as `noise`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

The [sampler](../../core/noise/) owns Perlin and fBM. The module registers `noise.NoiseProfile`, validates the settings and exposes `aego/noise` to scripts. Choose cell coordinates for a large map.

## Example

Sample adjacent chunks with one profile. Use the same global coordinate for their shared vertex and compare the results. Changing the seed changes the field on both sides.

[Noise and procedural generation](res/docs/noise.md) · [Data assets](../dataasset/README.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/noise -run '^TestNoiseProfileInheritanceAndInt64$'
```

[All modules](../README.md)
