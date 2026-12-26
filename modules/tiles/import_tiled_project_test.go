package tiles

import (
	"go.akarpov.ru/aego/modules/tiles/internal/mapfile"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
)

func TestTiledProjectGroupsAndExternalTilesets(t *testing.T) {
	const tmj = `{"orientation":"orthogonal","tilewidth":8,"tileheight":8,"tilesets":[{"firstgid":17,"source":"../sets/block.tsj"}],"layers":[
		{"type":"group","visible":false,"tintcolor":"#80ff0000","opacity":0.5,"offsetx":4,"layers":[
			{"type":"group","offsety":3,"layers":[{"type":"tilelayer","name":"Wall","width":1,"height":1,"opacity":0.5,"data":[17]},
				{"type":"objectgroup","objects":[{"id":12,"name":"ledge","x":3,"y":4,"properties":[{"name":"link","type":"object","value":12},{"name":"active","type":"bool","value":true}],"polyline":[{"x":0,"y":0},{"x":-2,"y":5}]}]}]}]},
		{"type":"tilelayer","name":"Front","width":1,"height":1,"data":[17]}]}`
	const tmx = `<map orientation="orthogonal" tilewidth="8" tileheight="8"><tileset firstgid="17" source="../sets/block.tsx"/>
		<group visible="0" tintcolor="#80ff0000" opacity="0.5" offsetx="4"><group offsety="3">
		<layer name="Wall" width="1" height="1" opacity="0.5"><data><tile gid="17"/></data></layer>
		<objectgroup><object id="12" name="ledge" x="3" y="4"><properties><property name="link" type="object" value="12"/><property name="active" type="bool" value="true"/></properties><polyline points="0,0 -2,5"/></object></objectgroup></group></group>
		<layer name="Front" width="1" height="1"><data><tile gid="17"/></data></layer></map>`
	files := fstest.MapFS{
		"maps/main.tmj": {Data: []byte(tmj)}, "maps/main.tmx": {Data: []byte(tmx)},
		"sets/block.tsj": {Data: []byte(`{"name":"Block","tilewidth":8,"tileheight":8,"columns":1,"tilecount":1,"image":"../art/wall.png"}`)},
		"sets/block.tsx": {Data: []byte(`<tileset name="Block" tilewidth="8" tileheight="8" columns="1" tilecount="1"><image source="../art/wall.png"/></tileset>`)},
	}
	for _, name := range []string{"maps/main.tmj", "maps/main.tmx"} {
		t.Run(name, func(t *testing.T) {
			image := ids.AssetID{Lo: 19}
			m, err := ImportTiledFile(files, name, func(path string) ids.AssetID {
				if path != "art/wall.png" {
					t.Fatalf("image path %q", path)
				}
				return image
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(m.Layers) != 2 || len(m.Objects) != 1 {
				t.Fatalf("layers=%d objects=%d", len(m.Layers), len(m.Objects))
			}
			wall, front := m.Layers[0], m.Layers[1]
			if wall.Name != "Wall" || wall.Visible || wall.Tint != mathx.ColorRGBA8(255, 0, 0, 128) || wall.Opacity != .25 || wall.Grid.Origin != mathx.V2(4, 3) || front.Name != "Front" || !front.Visible || front.Opacity != 1 {
				t.Fatal("group order, appearance or placement changed")
			}
			ref := wall.GetCell(CellCoord{}).Ref
			doc := m.Tilesets[ref.Tileset]
			if doc == nil || doc.Tile(ref.Tile) == nil || doc.Tile(ref.Tile).Base.Sprite != image {
				t.Fatal("external tile reference lost")
			}
			o := m.Objects[0]
			if o.Visible || o.Opacity != .5 || o.Properties["link"] != int64(12) || o.PropertyTypes["link"] != "object" || o.Properties["active"] != true || o.ID != 12 || o.Name != "ledge" || o.Position != mathx.V2(7, 7) || !slices.Equal(o.Polyline, []mathx.Vec2{{}, {X: -2, Y: 5}}) {
				t.Fatalf("object: %+v", o)
			}

		})
	}
	if m, err := ImportTiledTMX([]byte(tmx), nil); err == nil || m != nil {
		t.Fatal("standalone parser silently accepted an unresolved tileset")
	}
}

func TestLDtkLayerSourceIdentityAndTilesetLinks(t *testing.T) {
	project := []byte(`{"defs":{"tilesets":[{"uid":5,"tileGridSize":8,"pxWid":8,"pxHei":8}]},"levels":[{"iid":"level","externalRelPath":"cell.ldtkl"}]}`)
	level := []byte(`{"iid":"level","layerInstances":[{"iid":"f4cd6483-729e-4cc1-8433-efa7eff04eff","__identifier":"Floor","__type":"Tiles","__tilesetDefUid":5,"__gridSize":8,"visible":false,"gridTiles":[{"px":[0,0],"t":0}]}]}`)
	if out, err := ImportLDtk(project, nil, nil); err == nil || out != nil {
		t.Fatal("external level silently omitted")
	}
	out, err := ImportLDtk(project, func(string) ([]byte, error) { return level, nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	l := out.Levels[0].Layers[0]
	ref := l.GetCell(CellCoord{}).Ref
	if l.ID.String() != "f4cd6483729e4cc18433efa7eff04eff" || l.Name != "Floor" || l.Visible || l.Opacity != 1 || ref.Tileset.IsZero() || out.TilesetAssets[5] != ref.Tileset || out.Tilesets[5].Tile(ref.Tile) == nil {
		t.Fatal("lost LDtk identity, appearance or cell-to-tileset link")
	}
	if out, err := ImportLDtk(project, func(string) ([]byte, error) { return []byte(`{"iid":"unrelated","layerInstances":[]}`), nil }, nil); err == nil || out != nil {
		t.Fatal("accepted unrelated external level")
	}
}

func TestLevelImportSourceBudget(t *testing.T) {
	files := fstest.MapFS{
		"maps/a": {Data: []byte("123")},
		"maps/b": {Data: []byte("4567")},
	}
	reader := mapfile.New(files, 6)
	if _, err := reader.Read("maps"); err == nil {
		t.Fatal("directory accepted")
	}
	if data, err := reader.Read("maps/a"); err != nil || string(data) != "123" {
		t.Fatalf("first read: %q, %v", data, err)
	}
	if data, err := reader.Read("maps/b"); err == nil || data != nil || reader.Remaining() != 3 {
		t.Fatalf("over-budget read: %q, %v, remaining %d", data, err, reader.Remaining())
	}
}

func TestLDtkMultipleWorlds(t *testing.T) {
	files := fstest.MapFS{
		"map.ldtk":           {Data: []byte(`{"levels":[],"worlds":[{"iid":"upper","identifier":"High","levels":[{"iid":"first","identifier":"Room","worldX":-32,"layerInstances":[]}]},{"iid":"lower","identifier":"Deep","levels":[{"iid":"second","identifier":"Room","worldX":12,"externalRelPath":"rooms/second.ldtkl"}]}]}`)},
		"rooms/second.ldtkl": {Data: []byte(`{"iid":"second","layerInstances":[]}`)},
	}
	res, err := ImportLDtkFile(files, "map.ldtk", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Levels) != 2 || !slices.Equal(res.Dependencies, []string{"map.ldtk", "rooms/second.ldtkl"}) {
		t.Fatalf("imported %+v", res)
	}
	first, second := res.Levels[0], res.Levels[1]
	if first.WorldIID != "upper" || first.WorldIdentifier != "High" || first.WorldPos.X != -32 || second.WorldIID != "lower" || second.WorldIdentifier != "Deep" || second.WorldPos.X != 12 || second.IID != "second" {
		t.Fatalf("levels %+v, %+v", first, second)
	}
}

func TestTiledReimportRejectsMissingSourceTileEvenIfDestinationExists(t *testing.T) {
	files := fstest.MapFS{"bad.tmj": {Data: []byte(`{"tilewidth":8,"tileheight":8,"tilesets":[{"firstgid":1,"tilecount":1,"columns":1}],"layers":[{"id":3,"type":"tilelayer","width":1,"height":1,"data":[2]}]}`)}}
	m, err := ImportTiledFile(files, "bad.tmj", nil)
	if err != nil {
		t.Fatal(err)
	}
	tm := DefaultTilemap2D()
	tm.Tileset.ID = ids.NewAssetID()
	doc := asset.NewTileSetDoc(8, 8)
	doc.Tiles = append(doc.Tiles, asset.TileDef{ID: 2})
	if len(m.Diags) != 1 {
		t.Fatalf("unresolved GID diagnostics: %+v", m.Diags)
	}
	if _, err := PrepareTiledLayerImport(&tm, doc, m, "bad.tmj", 3); err == nil || tm.ChunkData != "" || tm.TiledImportData != "" {
		t.Fatal("unresolved source tile accepted or destination changed")
	}
}

func TestTiledEditableTileSetPreservesContoursAndSparseAnimation(t *testing.T) {
	files := fstest.MapFS{
		"main.tmj":  {Data: []byte(`{"tilewidth":8,"tileheight":8,"tilesets":[{"firstgid":1,"source":"ledge.tsj"}]}`)},
		"ledge.tsj": {Data: []byte(`{"name":"ledge","tilewidth":8,"tileheight":8,"tiles":[{"id":40,"animation":[{"tileid":9,"duration":90}],"objectgroup":{"offsetx":1,"objects":[{"id":1,"x":4,"y":1,"width":2,"height":3,"rotation":90},{"id":2,"polyline":[{"x":0,"y":0},{"x":2,"y":3}]},{"id":3,"polygon":[{"x":0,"y":0},{"x":0,"y":2},{"x":1,"y":2}]},{"id":4,"ellipse":true}]}},{"id":9}]}`)},
		"main.tmx":  {Data: []byte(`<map tilewidth="8" tileheight="8"><tileset firstgid="1" source="ledge.tsx"/></map>`)},
		"ledge.tsx": {Data: []byte(`<tileset name="ledge" tilewidth="8" tileheight="8"><tile id="40"><animation><frame tileid="9" duration="90"/></animation><objectgroup offsetx="1"><object id="1" x="4" y="1" width="2" height="3" rotation="90"/><object id="2"><polyline points="0,0 2,3"/></object><object id="3"><polygon points="0,0 0,2 1,2"/></object><object id="4"><ellipse/></object></objectgroup></tile><tile id="9"/></tileset>`)},
	}
	var reference string
	for _, pair := range [][2]string{{"main.tmj", "ledge.tsj"}, {"main.tmx", "ledge.tsx"}} {
		m, err := ImportTiledFile(files, pair[0], nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Diags) != 1 || m.Diags[0].Code != "TIL005" {
			t.Fatalf("expected loss for ellipse, got %+v", m.Diags)
		}
		src, err := m.TileSetSource("external:" + pair[1])
		if err != nil {
			t.Fatal(err)
		}
		if reference != "" && reference != string(src) {
			t.Fatal("XML and JSON produced different assets")
		}
		reference = string(src)
		doc, err := asset.ParseTileSet(src, "ledge.aetileset")
		if err != nil {
			t.Fatal(err)
		}
		td := doc.Tile(41)
		if doc.Tile(10) == nil || td == nil || len(td.AnimFrames) != 1 || td.AnimFrames[0].Tile != 10 || td.AnimFrames[0].DurationMS != 90 {
			t.Fatal("lost persistent tile or frame identity")
		}
		c := td.Base.Colliders
		if len(c) != 3 || !c[0].Closed || c[1].Closed || !c[2].Closed || !slices.Equal(c[0].Points, []mathx.Vec2{{X: 5, Y: 1}, {X: 5, Y: 3}, {X: 2, Y: 3}, {X: 2, Y: 1}}) || c[1].Points[1] != (mathx.Vec2{X: 3, Y: 3}) {
			t.Fatalf("unexpected collider geometry %+v", c)
		}
	}
}

func TestLDtkRejectUnrepresentableMerge(t *testing.T) {
	for _, cells := range []string{`{"px":[1,0],"t":0}`, `{"px":[0,0],"t":0},{"px":[0,0],"t":0}`} {
		files := fstest.MapFS{"map.ldtk": {Data: []byte(`{"defs":{"tilesets":[{"uid":1,"tileGridSize":8}]},"levels":[{"iid":"west","layerInstances":[{"iid":"floor","__type":"Tiles","__tilesetDefUid":1,"__gridSize":8,"gridTiles":[` + cells + `]}]}]}`)}}
		m, err := ImportLDtkFile(files, "map.ldtk", nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Levels[0].Diags) != 1 || m.Levels[0].Diags[0].Code != "TIL005" {
			t.Fatal("preflight lost placement diagnostic")
		}
		tm := DefaultTilemap2D()
		if plan, err := ReadLDtkLayerImport(files, "map.ldtk", "west", "floor", &tm, nil); err == nil || !strings.Contains(err.Error(), "TIL005") || plan.Baseline != "" {
			t.Fatal("lossy placement accepted", err)
		}
	}
}

func TestTiledTemplateImportReport(t *testing.T) {
	files := fstest.MapFS{
		"map.tmj": {Data: []byte(`{"orientation":"orthogonal","tilewidth":8,"tileheight":8,"layers":[{"type":"objectgroup","id":1,"name":"Doors","objects":[{"id":2,"x":6,"template":"door.tx"}]}]}`)},
		"map.tmx": {Data: []byte(`<map orientation="orthogonal" tilewidth="8" tileheight="8"><objectgroup id="1" name="Doors"><object id="2" x="6" template="door.tx"/></objectgroup></map>`)},
	}
	for _, file := range []string{"map.tmj", "map.tmx"} {
		m, err := ImportTiledFile(files, file, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Objects) != 1 || m.Objects[0].Position.X != 6 || len(m.Diags) != 1 || m.Diags[0].Code != CodeImportLoss || !strings.Contains(m.Diags[0].Message, "door.tx") {
			t.Fatalf("%s: %+v", file, m)
		}
	}
	for _, tiles := range []string{`[{"id":0},{"id":0}]`, `[{"id":0,"animation":[{"tileid":0,"duration":0}]}]`} {
		raw := []byte(`{"orientation":"orthogonal","tilewidth":8,"tileheight":8,"tilesets":[{"firstgid":1,"tiles":` + tiles + `}]}`)
		if m, err := ImportTiledJSON(raw, nil); err == nil || m != nil {
			t.Fatal("accepted invalid tile definition", tiles)
		}
	}
}
