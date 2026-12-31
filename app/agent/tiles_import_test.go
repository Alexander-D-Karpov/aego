package agent

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/scene"
)

func TestTiledPreflightReportsDependenciesAndLosses(t *testing.T) {
	s := materialSession(t)
	for name, source := range map[string]string{
		"map.tmx":  `<map orientation="orthogonal" tilewidth="8" tileheight="8"><tileset firstgid="1" source="wall.tsx"/><layer name="Floor" width="1" height="1"><data encoding="csv">1</data></layer></map>`,
		"wall.tsx": `<tileset tilewidth="8" tileheight="8" columns="1" tilecount="1"><image source="missing.png"/></tileset>`,
	} {
		if err := os.WriteFile(filepath.Join(s.Project.Root, name), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := Run(s, "tiles.preflight-tiled", Args{"file": "map.tmx"})
	if err != nil {
		t.Fatal(err)
	}
	value := out.Value.(map[string]any)
	diags := value["diagnostics"].([]tiles.ImportDiagnostic)
	if !slices.Equal(out.Files, []string{"map.tmx", "missing.png", "wall.tsx"}) || len(out.Changes) != 0 || len(diags) != 1 || diags[0].Code != "TIL005" || value["tilesets"] != 1 {
		t.Fatalf("unexpected preflight: %+v", out)
	}
	if err := os.Remove(filepath.Join(s.Project.Root, "wall.tsx")); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(s, "tiles.preflight-tiled", Args{"file": "map.tmx"}); err == nil {
		t.Fatal("missing external tileset accepted")
	}
}

func TestLDtkPreflightResolvesExternalLevelAndImage(t *testing.T) {
	s := materialSession(t)
	root := s.Project.Root
	for _, dir := range []string{"maps", "maps/rooms"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for name, src := range map[string]string{
		"maps/world.ldtk":       `{"defs":{"tilesets":[{"uid":1,"relPath":"../assets/rock.png","tileGridSize":8}]},"levels":[{"iid":"west","identifier":"West","externalRelPath":"rooms/west.ldtkl"}]}`,
		"maps/rooms/west.ldtkl": `{"iid":"west","layerInstances":[{"__identifier":"Floor","__type":"IntGrid","__cWid":1,"__cHei":1,"__gridSize":8,"intGridCsv":[2],"__tilesetDefUid":1,"autoLayerTiles":[{"px":[0,0],"t":0}]}]}`,
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := Run(s, "tiles.preflight-ldtk", Args{"file": "maps/world.ldtk"})
	if err != nil {
		t.Fatal(err)
	}
	v := out.Value.(map[string]any)
	levels := v["levels"].([]map[string]any)
	if !slices.Equal(out.Files, []string{"assets/rock.png", "maps/rooms/west.ldtkl", "maps/world.ldtk"}) || len(levels) != 1 || levels[0]["iid"] != "west" || levels[0]["intGrids"] != 1 || levels[0]["layers"] != 1 || len(v["diagnostics"].([]tiles.ImportDiagnostic)) != 2 {
		t.Fatalf("unexpected result: %+v", out)
	}
}

func TestTiledLayerImportReopenConflictAndHistory(t *testing.T) {
	s := materialSession(t)
	const file = "scenes/ground.aescene"
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(s.Project.Root, path), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("assets/ground.aetileset", `tileset version=1 tileWidth=8 tileHeight=8 nextTileID=3 { tile id=1 { name="Stone" } tile id=2 { name="Grass" } }`)
	if _, _, err := s.Pipeline.Scan(); err != nil {
		t.Fatal(err)
	}
	if b, err := s.Pipeline.ImportAll(); err != nil || len(b.Failed) > 0 {
		t.Fatalf("asset import: %+v %v", b, err)
	}
	id, ok := s.Pipeline.Lookup("assets/ground.aetileset")
	if !ok {
		t.Fatal("missing fixture")
	}
	write(file, fmt.Sprintf(`scene version=1 { node "54494c30303300000000000000000001" name="Ground" {component "tiles.Tilemap2D" version=1 { tileset=asset("%s") } } }`, id))
	args := Args{"file": file, "node": "Ground", "map": "floor.tmj", "layer-id": 7}
	setMap := func(name string, first int, data string) {
		write("floor.tmj", fmt.Sprintf(`{"tilewidth":8,"tileheight":8,"tilesets":[{"firstgid":%d,"name":"ground","tilecount":2,"columns":2}],"layers":[{"id":7,"type":"tilelayer","name":%q,"width":2,"height":1,"data":[%s]}]}`, first, name, data))
	}
	setMap("Floor", 1, "1,1")
	read := func() []byte {
		b, err := os.ReadFile(filepath.Join(s.Project.Root, file))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := read()
	args["dry-run"] = true
	out := materialCommand(t, s, "tiles.import-tiled-layer", args)
	if len(out.Value.(tiles.ReimportDiff).AddedCells) != 2 || !bytes.Equal(before, read()) {
		t.Fatal("preview did not return two additions without changes")
	}
	delete(args, "dry-run")
	materialCommand(t, s, "tiles.import-tiled-layer", args)
	after := read()
	if bytes.Equal(after, before) {
		t.Fatal("scene not saved")
	}
	setMap("Renamed layer", 17, "17,17")
	out = materialCommand(t, s, "tiles.import-tiled-layer", args)
	if len(out.Changes) != 0 || !bytes.Equal(after, read()) {
		t.Fatal("renamed layer or changed firstgid caused redundant edit after reopening")
	}
	_, _, doc, err := s.sceneDisk(file)
	if err != nil {
		t.Fatal(err)
	}
	host := &postCameraHost{doc: doc}
	s.host = host
	materialCommand(t, s, "tiles.set-cell", Args{"file": file, "node": "Ground", "x": 0, "y": 0, "tile": 2})
	local := doc.Bytes()
	setMap("Floor", 17, "0,18")
	args["dry-run"] = true
	out = materialCommand(t, s, "tiles.import-tiled-layer", args)
	diff := out.Value.(tiles.ReimportDiff)
	if len(diff.Conflicts) != 1 || diff.Conflicts[0].LocalEdited.Ref.Tile != 2 || len(diff.UpdatedCells) != 1 {
		t.Fatalf("unexpected diff: %+v", diff)
	}
	delete(args, "dry-run")
	if _, err := Run(s, "tiles.import-tiled-layer", args); err == nil || !bytes.Equal(local, doc.Bytes()) || host.edits != 1 {
		t.Fatal("conflict must preserve all cells")
	}
	setMap("Floor", 17, "17,18")
	materialCommand(t, s, "tiles.import-tiled-layer", args)
	changed := doc.Bytes()
	if host.edits != 2 {
		t.Fatal("merge must be one edit")
	}
	h, err := doc.Node("Ground")
	if err != nil {
		t.Fatal(err)
	}
	tm, _ := scene.Get[tiles.Tilemap2D](doc.Scene, h)
	for x := range int32(2) {
		if tm.LayerState().GetCell(tiles.CellCoord{X: x}).Ref.Tile != 2 {
			t.Fatalf("wrong tile at %d", x)
		}
	}
	gesture := host.last
	if _, err := doc.Apply(gesture.Inverse); err != nil || !bytes.Equal(doc.Bytes(), local) {
		t.Fatalf("undo baseline and cells: %v", err)
	}
	if _, err := doc.Apply(gesture.Redo); err != nil || !bytes.Equal(doc.Bytes(), changed) {
		t.Fatalf("redo baseline and cells: %v", err)
	}
}

func TestTiledMultiSetMappingAfterReopen(t *testing.T) {
	s := materialSession(t)
	const file = "scenes/ground.aescene"
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(s.Project.Root, path), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("bank.tsj", `{"name":"bank","tilecount":1,"columns":1}`)
	write("floor.tmj", `{"tilewidth":8,"tileheight":8,"tilesets":[{"firstgid":1,"source":"bank.tsj"},{"firstgid":17,"name":"bridge","tilecount":1,"columns":1}]}`)
	out := materialCommand(t, s, "tiles.preflight-tiled", Args{"file": "floor.tmj"})
	if !slices.Equal(out.Value.(map[string]any)["tilesetKeys"].([]string), []string{"embedded:bridge", "external:bank.tsj"}) {
		t.Fatal("preflight keys")
	}
	for key, name := range map[string]string{"external:bank.tsj": "stone", "embedded:bridge": "wood"} {
		args := Args{"file": "assets/" + name + ".aetileset", "map": "floor.tmj", "key": key}
		materialCommand(t, s, "tiles.import-tiled-tileset", args)
		if _, err := Run(s, "tiles.import-tiled-tileset", args); err == nil {
			t.Fatal("overwrote an existing TileSet")
		}
	}
	stone, _ := s.Pipeline.Lookup("assets/stone.aetileset")
	wood, _ := s.Pipeline.Lookup("assets/wood.aetileset")
	write(file, fmt.Sprintf(`scene version=1 { node "54494c30303300000000000000000001" name="Ground" {component "tiles.Tilemap2D" version=1 { tileset=asset("%s") } } }`, stone))
	setMap := func(sets, data string) {
		write("floor.tmj", fmt.Sprintf(`{"tilewidth":8,"tileheight":8,"tilesets":[%s],"layers":[{"id":7,"type":"tilelayer","width":2,"height":1,"data":[%s]}]}`, sets, data))
	}
	setMap(`{"firstgid":1,"source":"bank.tsj"},{"firstgid":17,"name":"bridge","tilecount":1,"columns":1}`, "1,17")
	args := Args{"file": file, "node": "Ground", "map": "floor.tmj", "layer-id": 7}
	if _, err := Run(s, "tiles.import-tiled-layer", args); err == nil {
		t.Fatal("ambiguous mapping accepted")
	}
	write("mapping.json", `{"external:bank.tsj":"assets/stone.aetileset","embedded:bridge":"assets/wood.aetileset"}`)
	args["mapping"] = "mapping.json"
	materialCommand(t, s, "tiles.import-tiled-layer", args)
	_, saved, doc, err := s.sceneDisk(file)
	if err != nil {
		t.Fatal(err)
	}
	node, err := doc.Node("Ground")
	if err != nil {
		t.Fatal(err)
	}
	tm, _ := scene.Get[tiles.Tilemap2D](doc.Scene, node)
	left := tm.LayerState().GetCell(tiles.CellCoord{}).Ref
	right := tm.LayerState().GetCell(tiles.CellCoord{X: 1}).Ref
	if left.Tile != 1 || right.Tile != 1 || left.Tileset != stone || right.Tileset != wood {
		t.Fatalf("reopened cells: %+v, %+v", left, right)
	}
	setMap(`{"firstgid":1,"name":"bridge","tilecount":1,"columns":1},{"firstgid":8,"source":"bank.tsj"}`, "8,1")
	delete(args, "mapping")
	if out := materialCommand(t, s, "tiles.import-tiled-layer", args); len(out.Changes) != 0 {
		t.Fatal("order/firstgid changed import")
	}
	write("mapping.json", `{"external:bank.tsj":"assets/wood.aetileset"}`)
	args["mapping"] = "mapping.json"
	if _, err := Run(s, "tiles.import-tiled-layer", args); err == nil {
		t.Fatal("silent reassignment of saved source key")
	}
	after, err := os.ReadFile(filepath.Join(s.Project.Root, file))
	if err != nil || !bytes.Equal(after, saved) {
		t.Fatalf("unexpected scene changes: %v", err)
	}
}

func TestLDtkLogicalLayerImportAfterReopen(t *testing.T) {
	s := materialSession(t)
	const file = "scenes/ground.aescene"
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(s.Project.Root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(file, `scene version=1 { node "54494c30303300000000000000000001" name="Ground" {component "tiles.Tilemap2D" version=1 { } } }`)
	write("level.ldtk", `{"levels":[{"iid":"west","layerInstances":[{"iid":"walls","__type":"IntGrid","__identifier":"Walls","__gridSize":8,"__pxTotalOffsetY":-4,"__opacity":0.5,"__cWid":1,"__cHei":1,"intGridCsv":[8]}]}]}`)
	args := Args{"file": file, "node": "Ground", "map": "level.ldtk", "level-iid": "west", "layer-iid": "walls", "dry-run": true}
	out := materialCommand(t, s, "tiles.import-ldtk-layer", args)
	edits := out.Value.(map[string]any)["intGridEdits"].([]tiles.LDtkGridChange)
	if len(edits) != 1 || edits[0].Source != 8 || len(out.Changes) > 0 {
		t.Fatal(out)
	}
	delete(args, "dry-run")
	materialCommand(t, s, "tiles.import-ldtk-layer", args)
	_, _, doc, err := s.sceneDisk(file)
	if err != nil {
		t.Fatal(err)
	}
	h, err := doc.Node("Ground")
	if err != nil {
		t.Fatal(err)
	}
	tm, _ := scene.Get[tiles.Tilemap2D](doc.Scene, h)
	if tm.Opacity != .5 || tm.Origin.Y != -.5 || tm.LDtkImportData == "" || tm.IntGridMap()[tiles.CellCoord{}] != 8 {
		t.Fatal("lost source ownership or IntGrid after reopen")
	}
	if out := materialCommand(t, s, "tiles.import-ldtk-layer", args); len(out.Changes) != 0 {
		t.Fatal("redundant import after reopening")
	}
	args["layer-iid"] = "other"
	if _, err := Run(s, "tiles.import-ldtk-layer", args); err == nil {
		t.Fatal("accepted missing source layer")
	}
}

func TestLDtkEditableAtlas(t *testing.T) {
	s := materialSession(t)
	const src = "world.ldtk"
	if err := os.WriteFile(filepath.Join(s.Project.Root, src), []byte(`{"defs":{"tilesets":[{"uid":7,"relPath":"assets/atlas.png","tileGridSize":8,"pxWid":16,"pxHei":8}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	args := Args{"file": "assets/floor.aetileset", "map": src, "uid": 7}
	if _, err := Run(s, "tiles.import-ldtk-tileset", args); err == nil {
		t.Fatal("accepted unresolved atlas")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 16, 8))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Project.Root, "assets/atlas.png"), buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Pipeline.Scan(); err != nil {
		t.Fatal(err)
	}
	if b, err := s.Pipeline.ImportAll(); err != nil || len(b.Failed) > 0 {
		t.Fatalf("import atlas: %+v %v", b, err)
	}
	materialCommand(t, s, "tiles.import-ldtk-tileset", args)
	b, err := os.ReadFile(filepath.Join(s.Project.Root, "assets/floor.aetileset"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := asset.ParseTileSet(b, "floor")
	if err != nil {
		t.Fatal(err)
	}
	id, ok := s.Pipeline.Lookup("assets/atlas.png")
	if !ok || len(doc.Tiles) != 2 || doc.Tiles[1].ID != 2 || doc.Tiles[1].Base.Region != [4]int32{8, 0, 8, 8} || doc.Tiles[1].Base.Sprite != id {
		t.Fatal("incorrect persisted atlas mapping")
	}
	if _, err := Run(s, "tiles.import-ldtk-tileset", args); err == nil {
		t.Fatal("overwrote existing tileset")
	}
}

func TestLDtkEntityLayerReopensWithSameIdentities(t *testing.T) {
	s := materialSession(t)
	const file = "scenes/entities.aescene"
	for name, body := range map[string]string{
		file:          `scene version=1 { node "54494c30303300000000000000000001" name="Landings" {component "tiles.Tilemap2D" version=1 {cellSize=[2,1]} } }`,
		"region.ldtk": `{"levels":[{"iid":"dock","layerInstances":[{"iid":"actors","__type":"Entities","__gridSize":8,"__pxTotalOffsetX":-8,"entityInstances":[{"iid":"arrival","__identifier":"Landing","px":[16,8],"width":8,"height":16,"__pivot":[0.5,1],"fieldInstances":[{"__identifier":"Exit","__type":"EntityRef","__value":{"entityIid":"gate"}}]},{"iid":"gate","__identifier":"Arch","px":[32,8],"width":8,"height":8}]}]}]}`,
	} {
		if err := os.WriteFile(filepath.Join(s.Project.Root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := Args{"file": file, "node": "Landings", "map": "region.ldtk", "level-iid": "dock", "layer-iid": "actors"}
	materialCommand(t, s, "tiles.import-ldtk-layer", args)
	_, _, doc, err := s.sceneDisk(file)
	if err != nil {
		t.Fatal(err)
	}
	h, err := doc.Node("Landings/Landing")
	if err != nil {
		t.Fatal(err)
	}
	mesh, ok := scene.Get[tiles.PolygonMesh2D](doc.Scene, h)
	if !ok || doc.Scene.Local(h).Position != mathx.V2(2, 1) || mesh.Vertices[0].Position != mathx.V2(-1, -2) {
		t.Fatal("entity lost its bounds, pivot, or placement")
	}
	if out := materialCommand(t, s, "tiles.import-ldtk-layer", args); len(out.Changes) != 0 {
		t.Fatal("unchanged entities created changes on reopen")
	}
}
