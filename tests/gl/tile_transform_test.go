//go:build aego_gltest

package gl

import (
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/modules/render2d"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/render"
	"go.akarpov.ru/aego/render/lighting"
	"go.akarpov.ru/aego/render/material"
	"go.akarpov.ru/aego/render/texture"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/frame"
	"go.akarpov.ru/aego/tests/lightinggolden"
)

type transformTiles struct {
	asset.Resolver
	doc   *asset.TileSetDoc
	image texture.Region
	white texture.Region
}

func (s transformTiles) Decoded(id ids.AssetID, key string, _ func() (any, error)) (any, error) {
	return s.doc, nil
}
func (s transformTiles) Texture(id ids.AssetID) (texture.Region, bool) {
	if id.Lo == 3 {
		return s.white, true
	}
	return s.image, true
}
func (transformTiles) Generation() uint32                    { return 1 }
func (transformTiles) Subscribe(func(asset.Reloaded)) func() { return func() {} }

func TestRenderedTileTransforms(t *testing.T) {
	r, dev, target := materialRig(t)
	colors := [4][4]byte{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}, {255, 255, 0, 255}}
	var data []byte
	for _, color := range colors {
		data = append(data, color[:]...)
	}
	image, err := dev.CreateTexture(gpu.TextureDesc{Width: 2, Height: 2, Format: gpu.TexRGBA8, Data: data})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.DestroyTexture(image)
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := module.Load(types, nil, tiles.New())
	if err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	set := ids.AssetID{Lo: 1}
	doc := asset.NewTileSetDoc(2, 2)
	doc.Tiles = []asset.TileDef{{ID: 1, Base: asset.TileAlternative{Sprite: ids.AssetID{Lo: 2}}}}
	res := transformTiles{doc: doc, image: texture.Whole(image, 2, 2)}
	sc := scene.New(types, res, scene.Options{})
	tm := scene.Add[tiles.Tilemap2D](sc, sc.Create(sc.Root(), "Painted corners"))
	*tm = tiles.DefaultTilemap2D()
	tm.Tileset.ID = set
	tm.CellSize = mathx.V2(8, 16)
	layer := tm.LayerState()
	for i := range 8 {
		layer.SetCell(tiles.CellCoord{X: int32(i % 4), Y: int32(i / 4)}, tiles.CellValue{Ref: tiles.TileRef{Tileset: set, Tile: 1}, Transform: tiles.TileTransform(i)})
	}
	runner := frame.New()
	runner.Bind(sc, r, res)
	world := engine.NewWorld("painted corners")
	world.SetView(frame.ServiceID, runner)
	runner.Prepare(32, 32, 1)
	runner.AddView(view.ScreenView(32, 32, 1), 0)
	for _, sys := range manifest.Systems {
		if sys.ID == tiles.SystemExtract {
			sys.System.Run(&engine.Context{World: world})
		}
	}
	draws := runner.Bucket(0).Sprites
	if len(draws) != 8 {
		t.Fatalf("extracted %d tiles", len(draws))
	}
	drawMaterialFrame(t, r, dev, target, func(v *render.ViewFrame) { v.Sprites(draws) })
	var pixels [32 * 32 * 4]byte
	if err := dev.ReadPixels(target, 0, 0, 32, 32, pixels[:]); err != nil {
		t.Fatal(err)
	}
	for i := range 8 {
		for quadrant, color := range colors {
			x, y := quadrant%2, quadrant/2
			if i&4 != 0 {
				x, y = y, x
			}
			if i&1 != 0 {
				x = 1 - x
			}
			if i&2 != 0 {
				y = 1 - y
			}
			x = i%4*8 + x*4 + 2
			y = i/4*16 + y*8 + 4
			offset := (y*32 + x) * 4
			got := [4]byte(pixels[offset : offset+4])
			if got != color {
				t.Fatalf("transform %d quadrant %d at (%d,%d): got %v, want %v", i, quadrant, x, y, got, color)
			}
		}
	}
	// A removed tile stays visible, then resolves after a TileSet remap.
	cell := tiles.CellCoord{}
	missing := tiles.CellValue{Ref: tiles.TileRef{Tileset: set, Tile: 99}}
	layer.SetCell(cell, missing)
	for _, remap := range []bool{false, true} {
		if remap {
			doc.Remap[99] = 1
		}
		runner.Prepare(32, 32, 1)
		runner.AddView(view.ScreenView(32, 32, 1), 0)
		for _, sys := range manifest.Systems {
			if sys.ID == tiles.SystemExtract {
				sys.System.Run(&engine.Context{World: world})
			}
		}
		draws = runner.Bucket(0).Sprites
		drawMaterialFrame(t, r, dev, target, func(v *render.ViewFrame) { v.Sprites(draws) })
		var px [4]byte
		if err := dev.ReadPixels(target, 2, 4, 1, 1, px[:]); err != nil {
			t.Fatal(err)
		}
		want := [4]byte{255, 0, 255, 255}
		if remap {
			want = colors[0]
		}
		if px != want || layer.GetCell(cell) != missing {
			t.Fatalf("remap %v: pixel %v, ref %+v", remap, px, layer.GetCell(cell))
		}
	}

}

type litTiles struct {
	transformTiles
	lit    *material.Material
	normal texture.Region
}

func (s litTiles) Material(id ids.AssetID) (*material.Material, bool) { return s.lit, id.Lo == 4 }

func (s litTiles) Texture(id ids.AssetID) (texture.Region, bool) {
	if id.Lo == 5 {
		return s.normal, true
	}
	return s.transformTiles.Texture(id)
}

func TestLitTileTransforms(t *testing.T) {
	e := newGLEngine(t)
	defer e.Close()
	rig, err := lightinggolden.New(e.GPU(), e.Caps(), e.VFS())
	if err != nil {
		t.Fatal(err)
	}
	defer rig.Close()
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := module.Load(types, nil, tiles.New())
	if err != nil {
		t.Fatal(err)
	}
	if err = types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	set := ids.AssetID{Lo: 1}
	doc := asset.NewTileSetDoc(1, 1)
	doc.Tiles = []asset.TileDef{{ID: 1, Base: asset.TileAlternative{Sprite: ids.AssetID{Lo: 2}, Normal: ids.AssetID{Lo: 5}, Material: ids.AssetID{Lo: 4}}}}
	res := litTiles{transformTiles: transformTiles{doc: doc, image: rig.Renderer.White()}, lit: rig.Lit, normal: rig.Normal}
	sc := scene.New(types, res, scene.Options{})
	tm := scene.Add[tiles.Tilemap2D](sc, sc.Create(sc.Root(), "Lit floors"))
	*tm = tiles.DefaultTilemap2D()
	tm.Tileset.ID = set
	tm.CellSize = mathx.V2(8, 16)
	layer := tm.LayerState()
	var expected []lightinggolden.Surface
	for i := range 8 {
		layer.SetCell(tiles.CellCoord{X: int32(i % 4), Y: int32(i / 4)}, tiles.CellValue{Ref: tiles.TileRef{Tileset: set, Tile: 1}, Transform: tiles.TileTransform(i)})
		s := lightinggolden.WhiteSurface()
		s.X, s.Y = float64(i%4*8+4), float64(i/4*16+8)
		s.Width, s.Height = 8, 16
		h, v := 1., 1.
		if i&1 != 0 {
			h = -1
		}
		if i&2 != 0 {
			v = -1
		}
		basis := [4]float64{h, 0, 0, v}
		if i&4 != 0 {
			basis = [4]float64{0, 2 * v, .5 * h, 0}
		}
		s.Normal = lightinggolden.NormalReference([3]byte{191, 223, 223}, basis, false, false)
		expected = append(expected, s)
	}
	run := frame.New()
	run.Bind(sc, rig.Renderer, res)
	world := engine.NewWorld("lit tile transforms")
	world.SetView(frame.ServiceID, run)
	run.Prepare(32, 32, 1)
	run.AddView(rig.View(), 0)
	for _, sys := range manifest.Systems {
		if sys.ID == tiles.SystemExtract {
			sys.System.Run(&engine.Context{World: world})
		}
	}
	draws := run.Bucket(0).Sprites
	if len(draws) != 8 {
		t.Fatalf("extracted %d tiles", len(draws))
	}
	light := lightinggolden.Light(lighting.Point)
	light.Position = mathx.V2(8, 7)
	in := lightinggolden.Input(lighting.LDR, light)
	for _, debug := range []bool{false, true} {
		if debug {
			in.Debug = lighting.DebugNormals
		}
		got, err := rig.Draw(&in, func(v *render.ViewFrame) { v.Sprites(draws) })
		if err != nil {
			t.Fatal(err)
		}
		want := lightinggolden.Reference(in, [4]float64{}, expected...)
		if err := lightinggolden.Compare(got, want, 2); err != nil {
			t.Fatalf("debug normals %v: %v", debug, err)
		}
	}
}

func TestCharacterDepthAcrossIsometricChunks(t *testing.T) {
	r, dev, target := materialRig(t)
	image, err := dev.CreateTexture(gpu.TextureDesc{Width: 2, Height: 1, Format: gpu.TexRGBA8, Data: []byte{255, 0, 0, 255, 0, 255, 0, 255}})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.DestroyTexture(image)
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := module.Load(types, nil, render2d.New(), tiles.New())
	if err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	doc := asset.NewTileSetDoc(1, 1)
	for i := range 2 {
		doc.Tiles = append(doc.Tiles, asset.TileDef{ID: asset.TileID(i + 1), Base: asset.TileAlternative{Sprite: ids.AssetID{Lo: 2}, Region: [4]int32{int32(i), 0, 1, 1}, Pivot: mathx.V2(.5, .5)}})
	}
	res := transformTiles{doc: doc, image: texture.Whole(image, 2, 1), white: r.White()}
	sc := scene.New(types, res, scene.Options{})
	group := sc.Create(sc.Root(), "Iso level")
	walls := sc.Create(group, "Walls")
	tm := scene.Add[tiles.Tilemap2D](sc, walls)
	*tm = tiles.DefaultTilemap2D()
	tm.Sort, tm.Projection = tiles.SortDepthY, tiles.ProjDiamondIso
	tm.CellSize = mathx.V2(16, 16)
	tm.Tileset.ID = ids.AssetID{Lo: 1}
	layer := tm.LayerState()
	for i := range 2 {
		layer.SetCell(tiles.CellCoord{X: int32(i - 1)}, tiles.CellValue{Ref: tiles.TileRef{Tileset: tm.Tileset.ID, Tile: asset.TileID(i + 1)}})
	}
	sc.SetPosition(walls, mathx.V2(16, 16))
	hero := sc.Create(group, "Character")
	sr := scene.Add[render2d.SpriteRenderer](sc, hero)
	*sr = render2d.DefaultSpriteRenderer()
	sr.Sprite.ID = ids.AssetID{Lo: 3}
	sr.SortByY = true
	sr.Size = mathx.V2(32, 32)
	sr.Tint = mathx.Color{B: 1, A: 1}
	world := engine.NewWorld("Iso scene")
	sc.Flush()
	for _, origin := range []float32{0, 10000, -10000} {
		sc.SetPosition(group, mathx.V2(0, origin))
		for _, tc := range []struct {
			y             float32
			left, overlap [3]byte
		}{
			{4, [3]byte{255, 0, 0}, [3]byte{0, 255, 0}},
			{12, [3]byte{0, 0, 255}, [3]byte{0, 255, 0}},
			{20, [3]byte{0, 0, 255}, [3]byte{0, 0, 255}},
		} {
			sc.SetPosition(hero, mathx.V2(12, tc.y))
			sc.UpdateTransforms()
			camera := view.ScreenView(32, 32, 1)
			camera.Camera.Position.Y += origin
			camera.Target = target
			camera.DoClear = true
			runner := frame.New()
			runner.Bind(sc, r, res)
			runner.Prepare(32, 32, 1)
			runner.AddView(camera, 0)
			world.SetView(frame.ServiceID, runner)
			for _, sys := range manifest.Systems {
				if sys.ID == tiles.SystemExtract || sys.ID == render2d.SystemExtract {
					sys.System.Run(&engine.Context{World: world})
				}
			}
			draws := runner.Bucket(0).Sprites
			if len(draws) != 3 {
				t.Fatalf("extracted %d sprites", len(draws))
			}
			if err := r.BeginFrame(dev.BeginFrame(32, 32), 32, 32, 1); err != nil {
				t.Fatal(err)
			}
			f := r.View(camera)
			f.Sprites(draws)
			f.End()
			r.EndFrame()
			dev.EndFrame()
			for x, want := range map[int][3]byte{6: tc.left, 12: tc.overlap} {
				var pixel [4]byte
				if err := dev.ReadPixels(target, x, 12, 1, 1, pixel[:]); err != nil {
					t.Fatal(err)
				}
				if [3]byte(pixel[:3]) != want {
					t.Fatalf("origin %g foot %g x %d: pixel %v, want %v", origin, tc.y, x, pixel, want)
				}
			}
		}
	}
}
