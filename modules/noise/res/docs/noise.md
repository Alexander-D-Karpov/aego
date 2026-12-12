---
id: noise
title: Noise fields
icon: view.grid
group: gameplay
order: 46
---

# Noise fields

Perlin samples a positional field, not a sequence of random numbers. The same seed and position always produce the same value and do not advance the world RNG. 2D Perlin is a separate field, not a slice of 3D Perlin.

Create a Data asset of type `noise.NoiseProfile`, or save a `.aedata` file:

```text
data version=1 type="noise.NoiseProfile" {
  seed=-9007199254740993
  frequency=0.025
  octaves=4
}
```

| Field | Default | Meaning |
| --- | --- | --- |
| Algorithm | `perlin` | Gradient noise algorithm |
| AlgorithmVersion | `1` | Numerical contract, independent of the data format |
| Dimensions | `d2` | `d2` for maps, `d3` for volumes or slices |
| Seed | `0` | Signed 64-bit integer; use decimal text at a JSON/JavaScript boundary |
| Frequency | `0.025` | Positive lattice frequency per input unit |
| Offset | `(0,0,0)` | Offset before frequency; Z is unused in 2D |
| Fractal | `fbm` | `none` samples one layer; `fbm` blends layers |
| Octaves | `4` | fBM layers, 1–16 |
| Lacunarity | `2` | Positive frequency multiplier between layers |
| Gain | `0.5` | Amplitude multiplier in `[0,1]` |
| OutputRange | `signed` | `signed` is `[-1,1]`; `unit` maps this to `[0,1]` |

Use `sdk.PrepareNoise` once and share the immutable sampler between jobs. `Sample2` and `Sample3` take float64 coordinates. For large grids, use `SampleCell2`/`SampleCell3` with integer coordinates and a local fraction, or `Fill2D`/`FillSlice3D` with a caller-owned buffer. Grids are row-major and limited to 1,048,576 samples. Validate before generation; cancellation can leave a partial buffer, so publish only on success.

Call `sampler.ValidateGrid(grid, depth)` before scheduling a region in smaller jobs. It checks the complete source bounds and the transformed coordinates of every active octave. A 2D field ignores depth.

In Aego Script, import `aego/noise`. `noise.Perlin2` and `noise.Perlin3` take a seed and position in lattice units. `Sample2`, `Sample3`, `SampleCell2`, and `SampleCell3` take a typed reference to a Noise Profile and apply its settings. Raw integer lattice vertices are zero; use cell centers or a fractional frequency for a varied field.

Sample shared vertices using the same global index and a local fraction of zero. For cell centers use `0.5`. Cell indices are limited to `±(2³¹−1)`, local fractions to `[0,1)`, and effective octave coordinates to `|q| < 2³¹`. Near the last cell, adding the local fraction can round up in float64. The cell API accepts the original cell and fraction and checks the rounded position after applying frequency and offset. Sample world coordinates rather than restarting the field at each chunk, and never normalize each chunk to its own minimum and maximum. Save the profile version and seed with the generator inputs.

Open the profile to preview the current settings before saving. The editor samples a 256 × 256 field at cell centers. Center X and Center Y move the sampled area in whole cells. Zoom enlarges the central part of the field. Hover to read a global position and its sampled value. For 3D profiles, Slice Z selects the depth. Palette and grid changes reuse the sampled field.

**Regenerate preview** samples the current seed again. The legend identifies the values or terrain classes shown by the palette. With the grid enabled, zoom in to see individual cells between the 32-cell chunk boundaries.

## Bake a visible elevation mask

Open a scene with a Tilemap2D, select the destination layer, then open a NoiseProfile. Move the preview center and zoom to frame the cells you want to generate. For a 3D profile, choose the Z slice first. Enable the biome preview to see the classification. **Bake visible IntGrid** names the destination scene and layer and applies the current profile edits, including an unsaved seed.

Each visible cell is sampled at its center. Adjust **Water threshold** and **Mountain threshold** in the biome preview. Bake stores both thresholds in the layer recipe so runtime regeneration reproduces the same classes. The defaults also apply to existing version 1 recipes. In the unit range, the default values below 0.47 produce water (1), values from 0.47 up to 0.56 produce land (2), and values at or above 0.56 produce high ground (3). One scene Undo restores the previous IntGrid and generation ownership. Repeat Bake after changing the profile to update generated cells. Locked cells, hand-painted values and manually erased cells are preserved.

To generate visible tiles in the same Undo step, set the primary TileSet and configure Terrain Patterns for classes 1, 2 and 3 before baking. A missing pattern or a conflicting hand-painted tile stops the operation before the scene changes. Use **Bake IntGrid Terrain** in Navigation & AI to apply new rules to an existing mask.

The layer stores the source profile reference and a versioned snapshot of the seed, settings, global sample area and Z slice. A saved scene can reproduce the baked mask after the profile changes.

---
id: aego/noise
---

The `aego/noise` module samples deterministic 2D and 3D Perlin and fBM fields without advancing the world RNG.

```aes run
package demo

import (
	"aego/log"
	"aego/noise"
)

script Sample {
	func Ready() {
		v := noise.Perlin2(42, Vec2{0.5, 0.5})
		log.Info(string(v))
	}
}
```

---
id: noise/field
parent: noise
order: 1
title: Field transects
try: Field.aescene
try_select: engine.Script
---

# Field transects

Use Frequency to set lattice units per cell. Enable FBM and vary Octaves (1–16), Lacunarity and Gain to change the detail across each transect. With one octave or zero gain the lines match single-layer Perlin. Volume selects a 3D field and Slice Z sets its depth in lattice units. Unit Range maps each result into [0,1]. Use Profile samples the bundled 2D profile with its own seed and layer settings. In scripts, `noise.FBM2` and `noise.FBM3` take a seed, lattice position, octave count, lacunarity and gain.

Hover over a line to read its sample coordinates and value.

---
id: noise/chunks
parent: noise
order: 2
title: Two chunks at one boundary
try: Chunks.aescene
try_select: engine.Script
---

# Two chunks at one boundary

The left and right paths sample global lattice coordinates on either side of zero. Reverse their generation order. The paths still meet at the middle marker. Change Origin to move the sample area into negative coordinates. Enable Show Whole to overlay all 65 samples from one continuous sweep. The white dots should lie on the colored paths even when you reverse the chunk order. Move the pointer horizontally to read the global cell index and signed noise value. This example uses float32 lattice coordinates. For large world indices use `noise.SampleCell2` with a profile.

---
id: noise/biomes
parent: noise
order: 3
title: Water and uplands
try: Biomes.aescene
try_select: engine.Script
---

# Water and uplands

Each marker is a cell center. Blue marks water. Green and amber mark low and high ground. Move the water threshold to flood low ground, then change the seed. The pale crosses mark deposits selected by an independent density field on land.
