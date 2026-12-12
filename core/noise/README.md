# CPU noise contract: `aego.perlin.hash`, version 1

The core depends on no world, loader or editor. It exposes raw Perlin, immutable prepared profiles, large cell coordinates and cancellable, caller-owned batch fills. `modules/noise` registers `noise.NoiseProfile` as ordinary `.aedata`; the SDK exposes the same types, and Aego Script calls the same sampler. The Tiles biome generator consumes a snapshot of three profiles without seeding from chunk coordinates.

| Existing mechanism | Decision and integration | Compatibility check |
| --- | --- | --- |
| Camera Shake gradient helper and particle value noise | Keep them unchanged; neither has this numerical contract | Existing camera and particle package tests |
| Shader includes and built-in noise texture | Keep GPU results independent of CPU generation | No shared resources or shader changes |
| Typed Data assets, register-on-build bindings and SDK | Reuse schema, data inheritance and typed references | Profile inheritance, full-width decimal seed and `.aes` compilation tests |
| Tiles cave generator | Keep its seeding and smoothing; use separate seeds for elevation, moisture and density | Map digest, chunk order and threshold-neighbor tests |

Each lattice coordinate is floored in float64 and converted to `int64`. The hash combines the seed bits with `x*0x9e3779b97f4a7c15 + y*0xd1b54a32d192ed03 + z*0x8cb92baa3f3d8dd7` modulo 2⁶⁴. Signed inputs convert directly to `uint64` modulo 2⁶⁴. The result uses the fixed two multiply/xor rounds in `mix`; no permutation array or 256-cell period is imposed.

In 2D the low three hash bits select `(1,1)`, `(-1,1)`, `(1,-1)`, `(-1,-1)`, `(1,0)`, `(-1,0)`, `(0,1)` or `(0,-1)`. In 3D the remainder modulo 3 selects XY, XZ or YZ, and bits 8 and 9 select the signs. Interpolation is X, then Y, then Z where applicable. The quintic fade is evaluated from the near endpoint using symmetry. Each dot product has magnitude at most 2, and interpolation is a convex blend, so the fixed scale is ½ without clamping or per-map normalization.

Settings are float32; coordinates, gradients and accumulation use float64. Explicit casts round multiply/add boundaries where fused operations would change results. The output is rounded once to float32 after fBM normalization and the optional `0.5 + 0.5*n` range conversion. Octave zero uses the original seed, while octave `i > 0` uses `mix(seed + i*0x9e3779b97f4a7c15)`. Accumulation is in ascending layer order. Zero gain and a one-layer fBM use the single-layer path. Batch sizes are capped at 1,048,576 samples, and cancellation is checked at least every 64 samples. To parallelize, split a grid into disjoint rectangles or rows and retain their global origins.

`noise_test.go` pins float32 bit patterns; `modules/tiles/noise_field_test.go` pins a biome map digest. Run these on each claimed CPU target, including Node/WASM, before changing the contract or claiming parity. A numerical change requires a new algorithm version; the `.aedata` format version and the biome recipe version are independent.
