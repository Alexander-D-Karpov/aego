package asset

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
)

func TestTileSetReferenceKind(t *testing.T) {
	id := ids.NewAssetID()
	ref := NewRef[TileSet](id)
	if ref.AssetRefID() != id || ref.AssetKind() != "tileset" {
		t.Fatalf("tileset reference: id=%v kind=%q", ref.AssetRefID(), ref.AssetKind())
	}
}

func TestTileSetTerrainSourceAndPreparedRoundTrip(t *testing.T) {
	d := NewTileSetDoc(16, 16)
	base := TerrainPeering{Center: 0, Edges: [4]int32{1, 2, -1, 3}, Corners: [4]int32{9, -1, 6, 7}}
	alt := TerrainPeering{Center: 2, Edges: [4]int32{-1, 3, 4, 0}, Corners: [4]int32{-1, -1, 1, 5}}
	d.Tiles = []TileDef{{ID: 9, Base: TileAlternative{Terrain: base}, Alternatives: []TileAlternative{{ID: 2, Terrain: alt}}}}
	reopened, err := ParseTileSet(MarshalTileSet(d), "canal.aetileset")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := EncodeTileSet(reopened)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := DecodeTileSet(raw)
	if err != nil {
		t.Fatal(err)
	}
	tile := prepared.Tile(9)
	if tile == nil || tile.Base.Terrain != base || tile.Alternatives[0].Terrain != alt {
		t.Fatalf("lost terrain across import: %+v", tile)
	}
	for _, source := range []string{`tileset version=2 {}`, `tileset version=1 {tile id=1 {terrain=[1,2]}}`, `tileset version=1 {tile id=1 {terrain=[0,1,2,3,4,-2,6,7,8]}}`} {
		if _, err := ParseTileSet([]byte(source), "bad.aetileset"); err == nil {
			t.Fatalf("accepted %s", source)
		}
	}
}

func TestTileSetIDExhaustionCannotReuseDeletedIDs(t *testing.T) {
	d, err := ParseTileSet([]byte("tileset version=1 { tile id=4294967295 {} }"), "maximum.aetileset")
	if err != nil {
		t.Fatal(err)
	}
	d.Tiles = nil
	reopened, err := ParseTileSet(MarshalTileSet(d), "maximum.aetileset")
	if err != nil || reopened.AllocateTileID() != 0 {
		t.Fatalf("wrapped ID after reopen: %v", err)
	}
	for _, src := range []string{`tileset {tile id=4294967297 {}}`, `tileset {tile id=-1 {}}`, `tileset {tile id=1 {alt id=65537 {}}}`, `tileset {tile id=1 {anim {frame tile=1 durationMs=-1 {}}}}`} {
		if _, err := ParseTileSet([]byte(src), "bad.aetileset"); err == nil {
			t.Fatalf("accepted narrowing conversion: %s", src)
		}
	}
}
