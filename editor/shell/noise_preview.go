package shell

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"math"
	"strconv"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/noise"
	"go.akarpov.ru/aego/editor/core/dataedit"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/render/texture"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const noisePreviewSide = 256
const noisePreviewRows = 8

type noisePreview struct {
	requested      bool
	device         gpu.Device
	image          gpu.TextureHandle
	pixels         []byte
	recolor        bool
	palette        previewPalette
	zoom           int32
	config         noise.Config
	sampler        noise.Sampler
	depth          float32
	requestedDepth float32
	panX           int32
	panY           int32
	requestedPanX  int64
	requestedPanY  int64
	rows           int
	values         [noisePreviewSide * noisePreviewSide]float32
	err            error
	seedErr        error
	bakeErr        error
	colored        bool
	showGrid       bool
	showBiomes     bool
	generateOnLoad bool
	thresholds     *tiles.ElevationThresholds
	targetRecipe   string
	recipeErr      error
}

func (v *noisePreview) advance(c noise.Config) {
	depth := v.depth
	if c.Dimensions != noise.D3 {
		depth = 0
	}
	px, py := int64(v.panX), int64(v.panY)
	base := math.Floor(float64(depth))
	z := noise.Axis{Cell: int64(base), Local: float64(depth) - base}
	if !v.requested || c != v.config || depth != v.requestedDepth || px != v.requestedPanX || py != v.requestedPanY {
		v.config, v.requestedDepth, v.requestedPanX, v.requestedPanY, v.rows, v.requested = c, depth, px, py, 0, true
		v.sampler, v.err = noise.Prepare(c)
		if v.err == nil {
			grid := noise.Grid{X: px - noisePreviewSide/2, Y: py - noisePreviewSide/2, Width: noisePreviewSide, Height: noisePreviewSide, Center: true}
			v.err = v.sampler.ValidateGrid(grid, z)
		}
		v.recolor = true
	}
	if v.err != nil || v.rows == noisePreviewSide {
		return
	}
	n := min(noisePreviewRows, noisePreviewSide-v.rows)
	g := noise.Grid{
		X:      px - noisePreviewSide/2,
		Y:      py + int64(v.rows-noisePreviewSide/2),
		Width:  noisePreviewSide,
		Height: n,
		Center: true,
	}
	dst := v.values[v.rows*noisePreviewSide:][:n*noisePreviewSide]
	if c.Dimensions == noise.D3 {
		v.err = v.sampler.FillSlice3D(context.Background(), dst, g, z)
	} else {
		v.err = v.sampler.Fill2D(context.Background(), dst, g)
	}
	if v.err == nil {
		v.rows += n
	}
}

func newNoiseSeed(doc *dataedit.Doc) error {
	var bits [8]byte
	if _, err := rand.Read(bits[:]); err != nil {
		return err
	}
	field, ok := doc.Type.Field("seed")
	if !ok {
		return noise.ErrParameters
	}
	return doc.Set(field, schema.Int64(int64(binary.LittleEndian.Uint64(bits[:]))), false)
}

func blendNoiseColor(a, b mathx.Color, t float32) mathx.Color {
	t = mathx.Clamp(t, 0, 1)
	a.R += (b.R - a.R) * t
	a.G += (b.G - a.G) * t
	a.B += (b.B - a.B) * t
	a.A = 1
	return a
}

// Restore the saved crop and classification once when the linked recipe changes.
func (v *noisePreview) followRecipe(encoded string) {
	if encoded == v.targetRecipe {
		return
	}
	v.targetRecipe = encoded
	v.thresholds, v.recipeErr, v.generateOnLoad = nil, nil, false
	if encoded == "" {
		return
	}
	r, err := tiles.DecodeElevationRecipe(encoded)
	if err != nil {
		v.recipeErr = err
		return
	}
	v.generateOnLoad = r.Version == tiles.RegionElevationVersion
	if r.Version >= 2 {
		v.thresholds = &r.Thresholds
	}
	for zoom := 1; zoom <= 16; zoom++ {
		side := noisePreviewSide / zoom
		if r.Grid.Width != side || r.Grid.Height != side {
			continue
		}
		offset := int64(noisePreviewSide/2 - (noisePreviewSide-side)/2)
		px, py := r.Grid.X+offset, r.Grid.Y+offset
		if px <= math.MaxInt32 && py <= math.MaxInt32 {
			v.zoom, v.panX, v.panY, v.depth = int32(zoom), int32(px), int32(py), r.Z
		}
		break
	}
}

func (v *noisePreview) effectiveThresholds() tiles.ElevationThresholds {
	if v.thresholds != nil {
		return *v.thresholds
	}
	return tiles.DefaultElevationThresholds()
}

func classifyPreviewBiomeColor(water, land, mountain mathx.Color, class int32) mathx.Color {
	switch class {
	case 1:
		return water
	case 3:
		return mountain
	default:
		return land
	}
}

type previewPalette struct {
	colored, biomes             bool
	thresholds                  tiles.ElevationThresholds
	water, land, mountain, high mathx.Color
}

func (v *noisePreview) updateImage(p previewPalette) error {
	if !v.image.IsZero() && !v.recolor && p == v.palette {
		return nil
	}
	if v.pixels == nil {
		v.pixels = make([]byte, 4*len(v.values))
	}
	for i, n := range v.values {
		if v.config.OutputRange == noise.Signed {
			n = .5 + .5*n
		}
		if !p.biomes && !p.colored {
			binary.LittleEndian.PutUint32(v.pixels[4*i:], mathx.Gray(n).PackRGBA8())
			continue
		}
		var c mathx.Color
		switch {
		case p.biomes:
			c = classifyPreviewBiomeColor(p.water, p.land, p.mountain, p.thresholds.Class(n))
		case p.colored && n < .5:
			c = blendNoiseColor(p.water, p.land, 2*n)
		case p.colored:
			c = blendNoiseColor(p.land, p.high, 2*n-1)
		}
		c.A = 1
		binary.LittleEndian.PutUint32(v.pixels[4*i:], c.PackRGBA8())
	}
	if v.image.IsZero() {
		h, err := v.device.CreateTexture(gpu.TextureDesc{Width: noisePreviewSide, Height: noisePreviewSide, Format: gpu.TexRGBA8, Data: v.pixels, Label: "noise.preview"})
		if err != nil {
			return err
		}
		v.image = h
	} else {
		if err := v.device.UpdateTextureRegion(v.image, gpu.TextureUpdate{Width: noisePreviewSide, Height: noisePreviewSide, Data: v.pixels}); err != nil {
			return err
		}
	}
	v.recolor, v.palette = false, p
	return nil
}

func (v *noisePreview) close() {
	if !v.image.IsZero() {
		v.device.DestroyTexture(v.image)
		v.image = gpu.TextureHandle{}
	}
	v.pixels = nil
}

func (v *noisePreview) draw(f *services.Frame, area mathx.Rect, doc *dataedit.Doc, editable bool, fields func(mathx.Rect), target string, bake func(ids.AssetID, tiles.ElevationRecipe, map[tiles.CellCoord]int32) error) {
	ui := f.UI
	if area.W < 480 || area.H < 245 {
		fields(area)
		return
	}
	width := min(area.W*.45, area.H)
	left := mathx.Rect{X: area.X, Y: area.Y, W: width, H: area.H}
	right := mathx.Rect{X: area.X + width, Y: area.Y, W: area.W - width, H: area.H}
	func() {
		ui.PushClip(right)
		defer ui.PopClip()
		ui.Region(right)
		defer ui.PopCursor()
		fields(right)
	}()
	ui.PushClip(left)
	defer ui.PopClip()
	ui.Region(left)
	defer ui.PopCursor()
	widgets.HeaderIcon(ui, "view.grid", i18n.Tr("editor.noise.preview", "Noise preview"), false)
	if v.recipeErr != nil {
		widgets.LabelWrapped(ui, v.recipeErr.Error(), true)
		return
	}
	if doc.Ptr() == nil {
		return
	}
	if len(doc.Issues()) > 0 {
		widgets.LabelWrapped(ui, doc.Issues()[0], true)
		return
	}
	if editable {
		text := strconv.FormatInt((*noise.Config)(doc.Ptr()).Seed, 10)
		widgets.Label(ui, i18n.Tr("editor.noise.seed", "Seed"))
		if _, committed := widgets.TextField(ui, ui.ID("noise-profile-seed"), &text); committed {
			value, err := strconv.ParseInt(text, 10, 64)
			if err == nil {
				field, ok := doc.Type.Field("seed")
				if ok {
					err = doc.Set(field, schema.Int64(value), false)
				} else {
					err = noise.ErrParameters
				}
			}
			v.seedErr = err
		}
	}
	if editable && widgets.Button(ui, i18n.Tr("editor.noise.new_seed", "New seed")) {
		v.seedErr = newNoiseSeed(doc)
	}
	if v.seedErr != nil {
		widgets.LabelWrapped(ui, v.seedErr.Error(), true)
	}
	params := *(*noise.Config)(doc.Ptr())
	widgets.LabelWrapped(ui, i18n.Tr("editor.noise.identity", "Seed: {seed} · v{version}", i18n.Int("seed", params.Seed), i18n.Int("version", int64(params.AlgorithmVersion))), true)
	widgets.Checkbox(ui, i18n.Tr("editor.noise.color", "Color scale"), &v.colored)
	widgets.Checkbox(ui, i18n.Tr("editor.noise.biomes", "Biome threshold preview"), &v.showBiomes)
	if v.showBiomes {
		if v.thresholds == nil {
			t := tiles.DefaultElevationThresholds()
			v.thresholds = &t
		}
		widgets.DragFloat(ui, ui.ID("water-limit"), i18n.Tr("editor.noise.water_limit", "Water threshold"), &v.thresholds.Water, .005)
		widgets.DragFloat(ui, ui.ID("mountain-limit"), i18n.Tr("editor.noise.mountain_limit", "Mountain threshold"), &v.thresholds.Mountain, .005)
	}
	if !v.effectiveThresholds().Valid() {
		widgets.LabelWrapped(ui, i18n.Tr("editor.noise.invalid_limits", "Both thresholds must be between 0 and 1, with water at or below mountain."), true)
		if !v.showBiomes {
			v.showBiomes = true
		}
		return
	}
	widgets.Checkbox(ui, i18n.Tr("editor.noise.grid", "Show 32x32 chunk grid"), &v.showGrid)
	widgets.DragInt(ui, ui.ID("noise-center-x"), i18n.Tr("editor.noise.center_x", "Center X"), &v.panX)
	widgets.DragInt(ui, ui.ID("noise-center-y"), i18n.Tr("editor.noise.center_y", "Center Y"), &v.panY)
	if v.zoom < 1 {
		v.zoom = 1
	}
	widgets.DragInt(ui, ui.ID("noise-zoom"), i18n.Tr("editor.noise.zoom", "Zoom"), &v.zoom)
	v.zoom = max(1, min(16, v.zoom))
	if params.Dimensions == noise.D3 {
		widgets.DragFloat(ui, ui.ID("noise-z"), i18n.Tr("editor.noise.slice", "Slice Z"), &v.depth, .125)
		v.depth = mathx.Clamp(v.depth, -32768, 32768)
	}
	if widgets.Button(ui, i18n.Tr("editor.noise.regenerate", "Regenerate preview")) {
		v.requested = false
	}
	v.advance(params)
	if v.err != nil {
		widgets.LabelWrapped(ui, v.err.Error(), true)
		return
	}
	if v.rows != noisePreviewSide {
		widgets.LabelDim(ui, i18n.Tr("editor.noise.calculating", "Calculating preview…"))
		return
	}
	if editable && target != "" {
		widgets.Checkbox(ui, i18n.Tr("editor.noise.generate_on_load", "Regenerate when the region loads"), &v.generateOnLoad)
		label := i18n.Tr("editor.noise.bake_mask", "Bake visible IntGrid into {layer}", i18n.Str("layer", target))
		if widgets.Button(ui, label) {
			v.bakeErr = bake(doc.ID, v.visibleRecipe(), v.visibleMask())
		}
		if v.bakeErr != nil {
			widgets.LabelWrapped(ui, v.bakeErr.Error(), true)
		}
	}
	cur := ui.Cursor()
	size := min(cur.W, left.Y+left.H-cur.Y-2*ui.Theme.RowHeight-ui.Theme.Padding*3)
	if size <= 0 {
		return
	}
	box := cur.Next(size)
	box.W = size
	side := noisePreviewSide / int(v.zoom)
	margin := (noisePreviewSide - side) / 2
	cell := size / float32(side)
	th := &ui.Theme
	palette := previewPalette{v.colored, v.showBiomes, v.effectiveThresholds(), th.Accent, th.PlayTint, th.TextDim, th.Error}
	if err := v.updateImage(palette); err != nil {
		widgets.LabelWrapped(ui, err.Error(), true)
		return
	}
	ui.List().Texture(texture.Whole(v.image, noisePreviewSide, noisePreviewSide).Sub(margin, margin, side, side), box, mathx.White)
	if v.showGrid {
		x0 := v.requestedPanX + int64(margin-noisePreviewSide/2)
		y0 := v.requestedPanY + int64(margin-noisePreviewSide/2)
		for i := range side {
			xBoundary := (x0+int64(i))%tiles.ChunkSize == 0
			yBoundary := (y0+int64(i))%tiles.ChunkSize == 0
			line := th.TextDim
			line.A = .25
			if xBoundary || cell >= 8 {
				col := line
				if xBoundary {
					col = th.Accent
				}
				ui.Rect(mathx.Rect{X: box.X + float32(i)*cell, Y: box.Y, W: 1, H: box.H}, col)
			}
			if yBoundary || cell >= 8 {
				col := line
				if yBoundary {
					col = th.Accent
				}
				ui.Rect(mathx.Rect{X: box.X, Y: box.Y + float32(i)*cell, W: box.W, H: 1}, col)
			}
		}
	}
	legend := cur.Next(th.RowHeight)
	labels := [3]string{"0", "0.5", "1"}
	if params.OutputRange == noise.Signed {
		labels = [3]string{"−1", "0", "1"}
	}
	swatches := [3]mathx.Color{mathx.Gray(0), mathx.Gray(.5), mathx.Gray(1)}
	if palette.biomes {
		labels = [3]string{i18n.Tr("editor.noise.water", "Water"), i18n.Tr("editor.noise.land", "Land"), i18n.Tr("editor.noise.mountains", "Mountains")}
		swatches = [3]mathx.Color{palette.water, palette.land, palette.mountain}
	} else if palette.colored {
		swatches = [3]mathx.Color{palette.water, palette.land, palette.high}
	}
	for i, label := range labels {
		x := legend.X + float32(i)*legend.W/3
		ui.Rect(mathx.Rect{X: x, Y: legend.Y + (legend.H-10)/2, W: 10, H: 10}, swatches[i])
		ui.TextIn(mathx.Rect{X: x + 14, Y: legend.Y, W: legend.W/3 - 14, H: legend.H}, label, th.Text, core.AlignLeft)
	}
	if p := ui.Mouse(); box.Contains(p) {
		x := margin + min(int((p.X-box.X)/cell), side-1)
		y := margin + min(int((p.Y-box.Y)/cell), side-1)
		gx := float64(v.requestedPanX+int64(x-noisePreviewSide/2)) + .5
		gy := float64(v.requestedPanY+int64(y-noisePreviewSide/2)) + .5
		widgets.Labelf(ui, "(%g, %g): %.5f", gx, gy, v.values[y*noisePreviewSide+x])
	}
}

// visibleMask reads the completed CPU field using the same crop as the texture.
func (v *noisePreview) visibleMask() map[tiles.CellCoord]int32 {
	side := noisePreviewSide / int(v.zoom)
	margin := (noisePreviewSide - side) / 2
	mask := make(map[tiles.CellCoord]int32, side*side)
	thresholds := v.effectiveThresholds()
	for y := range side {
		for x := range side {
			n := v.values[(y+margin)*noisePreviewSide+x+margin]
			if v.config.OutputRange == noise.Signed {
				n = .5 + .5*n
			}
			cell := tiles.CellCoord{X: int32(v.requestedPanX + int64(x+margin-noisePreviewSide/2)), Y: int32(v.requestedPanY + int64(y+margin-noisePreviewSide/2))}
			mask[cell] = thresholds.Class(n)
		}
	}
	return mask
}

func (v *noisePreview) visibleRecipe() tiles.ElevationRecipe {
	side := noisePreviewSide / int(v.zoom)
	margin := int64((noisePreviewSide-side)/2 - noisePreviewSide/2)
	version := 2
	if v.generateOnLoad {
		version = tiles.RegionElevationVersion
	}
	return tiles.ElevationRecipe{Version: version, Thresholds: v.effectiveThresholds(), Config: v.config, Z: v.requestedDepth, Grid: noise.Grid{X: v.requestedPanX + margin, Y: v.requestedPanY + margin, Width: side, Height: side, Center: true}}
}
