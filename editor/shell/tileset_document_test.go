package shell

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/code"
)

func TestTileSetSlicePreservesReferencesAndHistory(t *testing.T) {
	set := asset.NewTileSetDoc(8, 12)
	source := ids.NewAssetID()
	set.Tiles = []asset.TileDef{{ID: 31000, Base: asset.TileAlternative{Sprite: source, Region: [4]int32{2, 2, 8, 12}, Name: "Canal wall", Terrain: asset.EmptyTerrainPeering()}}}
	set.NextTileID = 41000
	set.Remap[41000] = 31000
	before := asset.MarshalTileSet(set)
	journal := code.New(before)
	layout := atlasSlice{width: 8, height: 12, margin: 2, spacing: 1}
	apply := func(source ids.AssetID, w, h int64) bool {
		t.Helper()
		changed, err := layout.apply(set, source, w, h)
		if err != nil {
			t.Fatal(err)
		}
		if changed {
			journal.ReplaceSnapshot(asset.MarshalTileSet(set), false)
		}
		return changed
	}
	if !apply(source, 21, 29) || len(set.Tiles) != 4 || set.Tiles[0].Base.Name != "Canal wall" || set.Tiles[1].ID != 41001 || set.Tiles[3].Base.Region != [4]int32{11, 15, 8, 12} {
		t.Fatalf("unexpected sliced tiles: %+v", set.Tiles)
	}
	if apply(source, 21, 29) {
		t.Fatal("repeated slice created tiles")
	}
	after := bytes.Clone(journal.Bytes())
	if !journal.Undo() || !bytes.Equal(journal.Bytes(), before) || journal.CanUndo() {
		t.Fatal("slice did not undo as one edit")
	}
	if !journal.Redo() || !bytes.Equal(journal.Bytes(), after) {
		t.Fatal("redo lost source")
	}
	reopened, err := asset.ParseTileSet(journal.Bytes(), "canal.aetileset")
	if err != nil || reopened.Tile(41001) == nil {
		t.Fatalf("reopen: %v", err)
	}
	if changed, err := layout.apply(set, source, 65535, 65535); changed || err == nil || !bytes.Equal(after, asset.MarshalTileSet(set)) {
		t.Fatal("oversized operation changed the document")
	}
}
