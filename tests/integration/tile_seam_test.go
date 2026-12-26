package integration

import (
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/physics2d"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/scene"
)

// A dynamic body traverses both directions over the negative/zero chunk seam.
func TestTileChainMovingBodyCrossesChunkBoundary(t *testing.T) {
	root := t.TempDir()
	writeProject(t, root, `scene version=1 {
		node "aa000000000000000000000000000001" name="Deck" {
			component "tiles.Tilemap2D" { tileset=asset("ab000000000000000000000000000001") }
			component "tiles.TilemapCollider2D" { friction=0 }
		}
		node "aa000000000000000000000000000002" name="Sled" {
			transform { position=[-2,-1] }
			component "physics.Body2D" { type=dynamic massMode=override mass=1 fixedRotation=true }
			component "physics.BoxCollider2D" { size=[0.4,0.4] friction=0 }
		}
	}`, nil)
	const set = `tileset version=1 tileWidth=1 tileHeight=1 nextTileID=2 {
		tile id=1 {
			sprite=asset("ae900000000000000000000000000010")
			collider closed=false { points=[0,0,1,0] }
			oneWay=true
			oneWayDir=[0,-1]
		}
	}`
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "assets", "deck.aetileset")
	if err := os.WriteFile(p, []byte(set), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p+".meta", []byte(`meta version=1 { id="ab000000000000000000000000000001" importer="tileset" importerVersion=2 settings {} }`), 0644); err != nil {
		t.Fatal(err)
	}
	app := openAt(t, root)
	sc := app.Scene
	h := sc.Find(sc.Root(), "Sled")
	tm, ok := scene.Get[tiles.Tilemap2D](sc, sc.Find(sc.Root(), "Deck"))
	if !ok {
		t.Fatal("missing deck layer")
	}
	id, _ := ids.ParseAssetID("ab000000000000000000000000000001")
	data, ok := app.Loader.TileSet(id)
	if !ok {
		t.Fatal("deck tileset did not import")
	}
	doc, err := asset.DecodeTileSet(data)
	if err != nil || len(doc.Tiles) != 1 || len(doc.Tiles[0].Base.Colliders) != 1 {
		t.Fatalf("deck has no prepared chain: %v, %v", doc, err)
	}
	for x := int32(-8); x <= 8; x++ {
		tm.LayerState().SetCell(tiles.CellCoord{X: x}, tiles.CellValue{Ref: tiles.TileRef{Tileset: id, Tile: asset.TileID(1)}})
	}
	if err := tm.MarkModifiedChecked(); err != nil {
		t.Fatal(err)
	}
	step := func() { app.Engine.Step(app.Driver()) }
	for range 100 {
		step()
	}
	q, ok := engine.ServiceOf[physics2d.Queries](app.Engine.MainWorld(), physics2d.ServiceID)
	if !ok {
		t.Fatal("missing physics queries")
	}
	for _, direction := range []float32{1, -1} {
		v, _, ok := q.BodyVelocity(h)
		if !ok {
			t.Fatal("missing sled body")
		}
		if err := q.ApplyImpulse(h, mathx.V2(3*direction-v.X, 0)); err != nil {
			t.Fatal(err)
		}
		for range 80 {
			step()
			p := sc.WorldPosition(h)
			if p.Y < -.24 || p.Y > -.16 {
				t.Fatalf("sled left the flat deck at %v", p)
			}
		}
		if p := sc.WorldPosition(h); p.X*direction < 1.6 {
			t.Fatalf("sled caught on chunk seam at %v", p)
		}
	}
}
