package tileset

import (
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
)

func TestImportTileSetPreservesTilesAndDependencies(t *testing.T) {
	doc := asset.NewTileSetDoc(16, 16)
	sprite := ids.AssetID{Lo: 7}
	id := doc.AllocateTileID()
	doc.Tiles = []asset.TileDef{{ID: id, Base: asset.TileAlternative{Sprite: sprite, Terrain: asset.EmptyTerrainPeering()}}}
	result, err := New().Import(&pipeline.ImportContext{Path: "terrain.aetileset", Source: asset.MarshalTileSet(doc)})
	if err != nil {
		t.Fatal(err)
	}
	if result.Kind != asset.ArtTileSet || len(result.Artifacts) != 1 || result.Artifacts[0].Kind != asset.ArtTileSet || len(result.Deps) != 1 || result.Deps[0] != sprite {
		t.Fatalf("unexpected import result: %+v", result)
	}
	decoded, err := asset.DecodeTileSet(result.Artifacts[0].Data)
	if err != nil || decoded.Tile(id) == nil || decoded.Tile(id).Base.Sprite != sprite {
		t.Fatalf("decoded TileSet lost its tile or sprite: %+v, %v", decoded, err)
	}
	if _, err := New().Import(&pipeline.ImportContext{Path: "broken.aetileset", Source: []byte("not a tileset")}); err == nil {
		t.Fatal("malformed TileSet was accepted")
	}
}
