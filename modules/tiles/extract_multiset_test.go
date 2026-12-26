package tiles

import (
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/render/material"
	"go.akarpov.ru/aego/render/mesh"
	"go.akarpov.ru/aego/render/shader"
	"go.akarpov.ru/aego/render/texture"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/frame"
)

type extractTileResolver struct {
	docs      map[ids.AssetID]*asset.TileSetDoc
	regions   map[ids.AssetID]texture.Region
	materials map[ids.AssetID]*material.Material
}

func (r *extractTileResolver) Material(id ids.AssetID) (*material.Material, bool) {
	m, ok := r.materials[id]
	return m, ok
}
func (r *extractTileResolver) Texture(id ids.AssetID) (texture.Region, bool) {
	v, ok := r.regions[id]
	return v, ok
}
func (*extractTileResolver) Mesh(ids.AssetID) (*mesh.Mesh, bool)   { return nil, false }
func (*extractTileResolver) Scene(ids.AssetID) ([]byte, bool)      { return nil, false }
func (*extractTileResolver) Prefab(ids.AssetID) ([]byte, bool)     { return nil, false }
func (*extractTileResolver) Generation() uint32                    { return 1 }
func (*extractTileResolver) Subscribe(func(asset.Reloaded)) func() { return func() {} }
func (r *extractTileResolver) Decoded(id ids.AssetID, _ string, _ func() (any, error)) (any, error) {
	return r.docs[id], nil
}

func TestExtractAnimatedTileUsesItsOwnTileSet(t *testing.T) {
	primaryID, secondaryID := ids.AssetID{Lo: 1}, ids.AssetID{Lo: 2}
	baseSprite, primaryFrame, secondaryFrame := ids.AssetID{Lo: 11}, ids.AssetID{Lo: 12}, ids.AssetID{Lo: 13}
	primary, secondary := asset.NewTileSetDoc(16, 16), asset.NewTileSetDoc(16, 16)
	primary.Tiles = []asset.TileDef{{ID: 2, Base: asset.TileAlternative{Sprite: primaryFrame}}}
	secondary.Tiles = []asset.TileDef{
		{ID: 1, Base: asset.TileAlternative{Sprite: baseSprite}, AnimFrames: []asset.TileAnimFrame{{Tile: 2, DurationMS: 100}}},
		{ID: 2, Base: asset.TileAlternative{Sprite: secondaryFrame}},
	}
	normal, emission, matID := ids.AssetID{Lo: 20}, ids.AssetID{Lo: 21}, ids.AssetID{Lo: 22}
	sh := &material.Shader{Domain: shader.DomainSprite, Features: shader.FeatureLighting,
		Schema: material.NewSchema(nil, 0, 0), Variants: []material.Variant{{}}}
	mat, ok := material.New("lit tile", sh, 0, shader.BlendPremultiplied)
	if !ok {
		t.Fatal("create lit material")
	}
	secondary.Tiles[1].Base.Normal = normal
	secondary.Tiles[1].Base.Emission = emission
	secondary.Tiles[1].Base.Material = matID
	secondary.Tiles[1].Base.Pivot = mathx.V2(0.25, 0.75)
	secondary.Tiles[1].Base.TextureOffset = mathx.V2(0.5, -0.25)
	secondary.Tiles[1].Base.Region = [4]int32{4, 0, 8, 8}
	for _, havePrimary := range []bool{true, false} {
		t.Run(map[bool]string{true: "primary-present", false: "primary-missing"}[havePrimary], func(t *testing.T) {
			resolver := &extractTileResolver{
				docs:      map[ids.AssetID]*asset.TileSetDoc{secondaryID: secondary},
				materials: map[ids.AssetID]*material.Material{matID: mat},
				regions: map[ids.AssetID]texture.Region{
					normal:         texture.Whole(gpu.TextureHandle{Index: 4, Gen: 1}, 16, 16),
					emission:       texture.Whole(gpu.TextureHandle{Index: 5, Gen: 1}, 16, 16),
					baseSprite:     texture.Whole(gpu.TextureHandle{Index: 1, Gen: 1}, 16, 16),
					primaryFrame:   texture.Whole(gpu.TextureHandle{Index: 2, Gen: 1}, 16, 16),
					secondaryFrame: texture.Whole(gpu.TextureHandle{Index: 3, Gen: 1}, 16, 16),
				},
			}
			if havePrimary {
				resolver.docs[primaryID] = primary
			}
			types, err := base.NewTypes()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := module.Load(types, nil, New()); err != nil {
				t.Fatal(err)
			}
			if err := types.Schema().Freeze(); err != nil {
				t.Fatal(err)
			}
			s := scene.New(types, resolver, scene.Options{})
			node := s.Create(s.Root(), "tiles")
			tm := scene.Add[Tilemap2D](s, node)
			*tm = DefaultTilemap2D()
			tm.Tileset.ID = primaryID
			tm.LayerState().SetCell(CellCoord{X: 1, Y: 1}, CellValue{Ref: TileRef{Tileset: secondaryID, Tile: 1}})
			world := engine.NewWorld("tile-extraction")
			runner := frame.New()
			runner.Bind(s, nil, resolver)
			world.SetView(frame.ServiceID, runner)
			runner.Prepare(64, 64, 1)
			runner.AddView(view.ScreenView(64, 64, 1), 0)
			(&extractSystem{}).Run(&engine.Context{World: world})
			draws := runner.Bucket(0).Sprites
			if len(draws) != 1 || draws[0].Region.Texture.Index != 3 {
				t.Fatalf("secondary tile animation resolved the wrong frame: %+v", draws)
			}
			d := draws[0]
			if d.Origin != secondary.Tiles[1].Base.Pivot || d.Position != tm.LayerState().Grid.CellToLocal(CellCoord{X: 1, Y: 1}).Add(secondary.Tiles[1].Base.TextureOffset) {
				t.Fatalf("animated frame lost its pivot or texture offset: origin=%v position=%v", d.Origin, d.Position)
			}
			if !d.Lighting || d.Material != mat || d.Normal.Texture.Index != 4 || d.Emission.Region.Texture.Index != 5 ||
				d.Emission.Mode != texture.EmissionRGB || d.Normal.UVMin.X != .25 || d.Emission.Region.UVMax.X != .75 {
				t.Fatalf("animated frame lost its lit surface or atlas crop: %+v", d)
			}
		})
	}
}
