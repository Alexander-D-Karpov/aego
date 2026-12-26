package integration

import (
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
)

func TestTileSetAssetCreateSaveReopen(t *testing.T) {
	root := copyProject(t, "../../examples/topdown")
	ed := openProject(t, root)
	const path = "assets/canal.aetileset"
	for _, action := range ed.CreateActions {
		if action.Key != "tiles.tileset" {
			continue
		}
		if err := action.RunInFolder("assets"); err != nil {
			t.Fatal(err)
		}
		qs := ed.TakeQuestions()
		if len(qs) != 1 {
			t.Fatalf("expected create prompt, got %d", len(qs))
		}
		qs[0].Submit([]string{path})
		id, ok := ed.Pipeline.Lookup(path)
		if !ok || id == (ids.AssetID{}) {
			t.Fatal("tile set not created")
		}
		doc := ed.Docs.AssetDocument(id)
		if doc == nil || doc.Handler != "editor.tileset" || doc.Source == nil || !doc.Source.ExplicitSave {
			t.Fatalf("wrong document: %+v", doc)
		}
		set, err := asset.ParseTileSet(doc.Source.Code.Bytes(), path)
		if err != nil {
			t.Fatal(err)
		}
		set.Tiles = append(set.Tiles, asset.TileDef{ID: set.AllocateTileID(), Base: asset.TileAlternative{Name: "Canal", Terrain: asset.EmptyTerrainPeering()}})
		doc.Source.Code.ReplaceSnapshot(asset.MarshalTileSet(set), false)
		if err := ed.UndoAsset(doc); err != nil || doc.Dirty() {
			t.Fatalf("undo: %v", err)
		}
		if err := ed.RedoAsset(doc); err != nil || !doc.Dirty() {
			t.Fatalf("redo: %v", err)
		}
		if err := ed.SaveAsset(doc); err != nil || doc.Dirty() {
			t.Fatalf("save: %v", err)
		}
		if err := ed.Docs.CloseAsset(id, false); err != nil {
			t.Fatal(err)
		}
		reopened, err := ed.OpenAsset(id)
		if err != nil {
			t.Fatal(err)
		}
		set, err = asset.ParseTileSet(reopened.Source.Code.Bytes(), path)
		if err != nil || len(set.Tiles) != 1 || set.Tiles[0].Base.Name != "Canal" {
			t.Fatalf("reopen: %v", err)
		}
		saved, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		reopened.Source.Code.ReplaceSnapshot([]byte("tileset version=2 {}"), false)
		if err := ed.SaveAsset(reopened); err == nil {
			t.Fatal("saved unsupported source version")
		}
		disk, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || string(disk) != string(saved) {
			t.Fatalf("failed save changed disk: %v", err)
		}
		return
	}
	t.Fatal("TileSet creation missing from Assets")
}
