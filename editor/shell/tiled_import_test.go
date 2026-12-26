package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	editorctx "go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/selection"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/scene"
)

type tiledImportResolver struct {
	asset.Resolver
	id   ids.AssetID
	data []byte
}

func (r tiledImportResolver) TileSet(id ids.AssetID) ([]byte, bool) { return r.data, id == r.id }

func TestTiledPanelMergeIntoSelectedDocument(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "wall.tmx"), []byte(`<map tilewidth="8" tileheight="8"><tileset firstgid="20" name="rock" tilewidth="8" tileheight="8" columns="0"><tile id="41"/><tile id="9"/></tileset><layer id="2" name="Banks" width="1" height="1"><data encoding="csv">29</data></layer></map>`), 0600); err != nil {
		t.Fatal(err)
	}
	a, d, tm := importTestDocument(t, root)
	importLayer := a.newNavigationPanel().Deps.ImportTiled
	if _, err := importLayer("wall.tmx", 2, "", false); err != nil || tm.TiledImportData != "" || d.History.CanUndo() {
		t.Fatalf("preview: %v", err)
	}
	if _, err := importLayer("wall.tmx", 2, "", true); err != nil {
		t.Fatal(err)
	}
	assertTile := func(want asset.TileID) {
		t.Helper()
		if got := tm.LayerState().GetCell(tiles.CellCoord{}).Ref.Tile; got != want {
			t.Fatalf("got tile %d, want %d", got, want)
		}
	}
	assertTile(10)
	saved := tm.TiledImportData
	if saved == "" {
		t.Fatal("missing source baseline")
	}
	if _, err := importLayer("wall.tmx", 2, "", true); err != nil {
		t.Fatal(err)
	}
	if err := d.History.Undo(); err != nil || tm.TiledImportData != "" || d.History.CanUndo() {
		t.Fatalf("undo: %v", err)
	}
	assertTile(0)
	if err := d.History.Redo(); err != nil || tm.TiledImportData != saved {
		t.Fatalf("redo: %v", err)
	}
	assertTile(10)
}

func importTestDocument(t *testing.T, root string) (*App, *document.SceneDocument, *tiles.Tilemap2D) {
	t.Helper()
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = module.Load(types, nil, tiles.New()); err != nil {
		t.Fatal(err)
	}
	if err = types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	set := asset.NewTileSetDoc(8, 8)
	set.Tiles = []asset.TileDef{{ID: 10, Base: asset.TileAlternative{Terrain: asset.EmptyTerrainPeering()}}}
	data, err := asset.EncodeTileSet(set)
	if err != nil {
		t.Fatal(err)
	}
	resolver := tiledImportResolver{id: ids.NewAssetID(), data: data}
	m := document.NewManager(document.Options{Root: root, Types: types, Resolver: resolver})
	sc := scene.New(types, resolver, scene.Options{})
	d := m.New("river.aescene", sc)
	a := &App{opt: Options{Project: &project.Project{Root: root}}, ctx: &editorctx.Editor{Docs: m, Selection: selection.New()}}
	h := sc.Create(sc.Root(), "River")
	tm := scene.Add[tiles.Tilemap2D](sc, h)
	*tm = tiles.DefaultTilemap2D()
	tm.Tileset.ID = resolver.id
	a.ctx.Selection.Set(selection.Item{Doc: d.ID, Node: sc.ID(h)})
	return a, d, tm
}

func TestLDtkPanelReimportBothFields(t *testing.T) {
	root := t.TempDir()
	a, d, tm := importTestDocument(t, root)
	write := func(name, src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("world.ldtk", `{"defs":{"tilesets":[{"uid":2,"tileGridSize":8,"pxWid":80,"pxHei":8}]},"levels":[{"iid":"west","externalRelPath":"west.ldtkl"}]}`)
	layer := func(name, grid, visual string) {
		write("west.ldtkl", fmt.Sprintf(`{"iid":"west","layerInstances":[{"iid":"floor","__type":"IntGrid","__identifier":%q,"__cWid":2,"__cHei":1,"__gridSize":8,"__tilesetDefUid":2,"intGridCsv":[%s],"autoLayerTiles":[%s]}]}`, name, grid, visual))
	}
	const tile = `{"t":9,"px":[-8,0],"f":1}`
	layer("Floor", "2,0", tile)
	run := func(apply bool) string {
		t.Helper()
		msg, err := a.newNavigationPanel().Deps.ImportLDtk("world.ldtk", "west", "floor", apply)
		if err != nil {
			t.Fatal(err)
		}
		return msg
	}
	run(false)
	if d.History.CanUndo() || tm.LDtkImportData != "" {
		t.Fatal("preview edited scene")
	}
	run(true)
	old := tm.LDtkImportData
	c := tiles.CellCoord{X: -1}
	v := tm.LayerState().GetCell(c)
	if old == "" || v.Ref.Tile != 10 || v.Ref.Tileset != tm.Tileset.ID || v.Transform != tiles.TransformFlipH || tm.IntGridMap()[tiles.CellCoord{}] != 2 {
		t.Fatal("failed to import tiles and logical cells")
	}
	layer("Renamed", "2,0", tile)
	run(true)
	if err := d.History.Undo(); err != nil || d.History.CanUndo() || tm.LDtkImportData != "" || !tm.LayerState().GetCell(c).IsEmpty() || tm.IntGridData != "" {
		t.Fatalf("undo: %v", err)
	}
	if err := d.History.Redo(); err != nil || tm.LDtkImportData != old {
		t.Fatalf("redo: %v", err)
	}
	tm.IntGridData = tiles.EncodeIntGrid(map[tiles.CellCoord]int32{{}: 4})
	layer("Renamed", "3,5", "")
	if msg := run(true); !strings.Contains(msg, "(0, 0)") || tm.LayerState().GetCell(c) != v || tm.LDtkImportData != old || tm.IntGridMap()[tiles.CellCoord{X: 1}] != 0 {
		t.Fatal("partial import on conflict", msg)
	}
	layer("Renamed", "2,5", "")
	run(true)
	if !tm.LayerState().GetCell(c).IsEmpty() || tm.IntGridMap()[tiles.CellCoord{}] != 4 || tm.IntGridMap()[tiles.CellCoord{X: 1}] != 5 {
		t.Fatal("failed to clear last visual tile or retain independent grid edit")
	}
}

func TestTiledGroupAppearanceConflictAndUndo(t *testing.T) {
	root := t.TempDir()
	a, d, tm := importTestDocument(t, root)
	tm.CellSize = mathx.V2(2, 4)
	write := func(opacity string, visible bool, gid int) {
		t.Helper()
		src := fmt.Sprintf(`<map tilewidth="8" tileheight="16"><tileset firstgid="1" name="rock" tilewidth="8" tileheight="16" columns="0"><tile id="9"/></tileset><group offsetx="-2" opacity=".5" tintcolor="#80804020"><layer id="2" name="Floor" width="1" height="1" offsetx="6" offsety="-8" opacity="%s" visible="%t"><data encoding="csv">%d</data></layer></group></map>`, opacity, visible, gid)
		if err := os.WriteFile(filepath.Join(root, "map.tmx"), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(apply bool) string {
		t.Helper()
		msg, err := a.newNavigationPanel().Deps.ImportTiled("map.tmx", 2, "", apply)
		if err != nil {
			t.Fatal(err)
		}
		return msg
	}
	write(".5", true, 10)
	if msg := run(false); !strings.Contains(msg, "opacity") || tm.Opacity != 1 || d.History.CanUndo() {
		t.Fatal("preview", msg)
	}
	run(true)
	verify := func() {
		t.Helper()
		if tm.Opacity != .25 || tm.Origin != mathx.V2(1, -2) || tm.Tint.SRGBA32() != 0x80402080 || tm.LayerState().GetCell(tiles.CellCoord{}).Ref.Tile != 10 {
			t.Fatal("imported appearance", tm.Origin, tm.Opacity, tm.Tint)
		}
	}
	verify()
	if err := d.History.Undo(); err != nil || tm.Opacity != 1 || tm.Origin != (mathx.Vec2{}) || tm.Tint != mathx.White || tm.TiledImportData != "" {
		t.Fatal("Undo", err)
	}
	if err := d.History.Redo(); err != nil {
		t.Fatal(err)
	}
	verify()
	before := tm.TiledImportData
	tm.Opacity = .75
	write(".5", false, 0)
	if msg := run(true); !strings.Contains(msg, "opacity") || tm.Opacity != .75 || tm.ChunkData == "" || tm.TiledImportData != before {
		t.Fatal("conflict", msg)
	}
	tm.Opacity = .25
	run(true)
	if tm.Opacity != 0 || !tm.LayerState().GetCell(tiles.CellCoord{}).IsEmpty() {
		t.Fatal("hidden source layer")
	}
	write(".5", true, 10)
	run(true)
	verify()
}

func TestTiledObjectLayerHistoryAndConflicts(t *testing.T) {
	root := t.TempDir()
	write := func(label string, x int, extra string) {
		t.Helper()
		source := fmt.Sprintf(`{"tilewidth":8,"tileheight":8,"layers":[{"id":3,"type":"objectgroup","offsetx":8,"objects":[{"id":21,"name":%q,"x":%d,"y":-8,"width":16,"height":8,"properties":[{"name":"gate","type":"object","value":22}]},{"id":22,"name":"Gate","point":true,"x":0,"y":0}%s]}]}`, label, x, extra)
		if err := os.WriteFile(filepath.Join(root, "objects.tmj"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("Pier", 8, "")
	a, d, _ := importTestDocument(t, root)
	apply := a.newNavigationPanel().Deps.ImportTiled
	sc := d.Scene()
	parent := sc.Find(sc.Root(), "River")
	if _, err := apply("objects.tmj", 3, "", false); err != nil || d.History.CanUndo() {
		t.Fatalf("preview: %v", err)
	}
	if _, err := apply("objects.tmj", 3, "", true); err != nil {
		t.Fatal(err)
	}
	n := sc.Find(parent, "Pier")
	id := sc.ID(n)
	mesh, ok := scene.Get[tiles.PolygonMesh2D](sc, n)
	if !ok || len(mesh.Vertices) != 4 || sc.Local(n).Position != mathx.V2(2, -1) {
		t.Fatal("lost editable rectangle or layer offset")
	}
	tm, _ := scene.Get[tiles.Tilemap2D](sc, parent)
	gate := sc.Find(parent, "Gate")
	if gate.IsZero() || !strings.Contains(tm.TiledImportData, sc.ID(gate).String()) {
		t.Fatalf("missing gate %v in baseline %s", gate, tm.TiledImportData)
	}
	if err := d.History.Undo(); err != nil || !sc.Handle(id).IsZero() || tm.TiledImportData != "" {
		t.Fatalf("undo %v", err)
	}
	if err := d.History.Redo(); err != nil || sc.Handle(id).IsZero() {
		t.Fatalf("redo %v", err)
	}
	write("Dock", 16, "")
	if msg, err := apply("objects.tmj", 3, "", true); err != nil || strings.Contains(msg, "(21)") {
		t.Fatalf("rename: %s %v", msg, err)
	}
	if sc.ID(sc.Find(parent, "Dock")) != id {
		t.Fatal("rename replaced the source identity")
	}
	sc.SetPosition(sc.Handle(id), mathx.V2(10, 10))
	write("Dock", 32, `,{"id":24,"name":"Rope","polyline":[{"x":0,"y":0},{"x":8,"y":8}]}`)
	if msg, err := apply("objects.tmj", 3, "", true); err != nil || !strings.Contains(msg, "21") || !sc.Find(parent, "Rope").IsZero() {
		t.Fatalf("conflicting object merge: %s %v", msg, err)
	}
	write("Dock", 16, `,{"id":24,"name":"Rope","polyline":[{"x":0,"y":0},{"x":8,"y":8}]}`)
	if _, err := apply("objects.tmj", 3, "", true); err != nil {
		t.Fatal(err)
	}
	rope, ok := scene.Get[tiles.SplineMesh2D](sc, sc.Find(parent, "Rope"))
	if !ok || len(rope.Curve.Points) != 2 || sc.Local(sc.Handle(id)).Position != mathx.V2(10, 10) {
		t.Fatal("local edit or imported line lost")
	}
}

func TestTiledIsometricObjectLayer(t *testing.T) {
	root := t.TempDir()
	body := `<map orientation="isometric" tilewidth="16" tileheight="8"><tileset firstgid="20" name="stone" tilewidth="8" tileheight="8" columns="0"><tile id="9"/></tileset><objectgroup id="3" offsetx="16"><object id="5" name="Stone" x="8" y="0" width="16" height="8" gid="2147483677"/><object id="6" name="Diamond" x="8" y="8" width="8" height="8"/></objectgroup></map>`
	if err := os.WriteFile(filepath.Join(root, "island.tmx"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	a, d, tm := importTestDocument(t, root)
	target := tm.Tileset.ID
	importLayer := a.newNavigationPanel().Deps.ImportTiled
	if _, err := importLayer("island.tmx", 3, "", true); err != nil {
		t.Fatal(err)
	}
	sc := d.Scene()
	parent := sc.Find(sc.Root(), "River")
	h := sc.Find(parent, "Stone")
	tile, ok := scene.Get[tiles.Tilemap2D](sc, h)
	if !ok || tile.Tileset.ID != target || tile.Origin != mathx.V2(-.5, -1) || sc.Local(h).Position != mathx.V2(1.5, .5) {
		t.Fatal("wrong isometric tile pivot or position")
	}
	cell := tile.LayerState().GetCell(tiles.CellCoord{})
	if cell.Ref.Tile != 10 || cell.Transform != tiles.TransformFlipH {
		t.Fatalf("wrong local tile or flip: %+v", cell)
	}
	diamond, ok := scene.Get[tiles.PolygonMesh2D](sc, sc.Find(parent, "Diamond"))
	if !ok || len(diamond.Vertices) != 4 || diamond.Vertices[1].Position != mathx.V2(.5, .5) || diamond.Vertices[3].Position != mathx.V2(-.5, .5) {
		t.Fatal("rectangle did not project to a diamond")
	}
}

func TestImportedObjectReferencesAcrossLayerCopies(t *testing.T) {
	for _, format := range []string{"Tiled", "LDtk"} {
		t.Run(format, func(t *testing.T) {
			a, d, _ := importTestDocument(t, t.TempDir())
			sc := d.Scene()
			newLayer := func(name string) scene.NodeHandle {
				h := sc.Create(sc.Root(), name)
				*scene.Add[tiles.Tilemap2D](sc, h) = tiles.DefaultTilemap2D()
				sc.Flush()
				return h
			}
			target := tiles.ObjectLayerSource{Format: format, Project: "world", Level: "town", Layer: "gates", CellSize: mathx.V2(8, 8),
				Objects: []tiles.MapObject{{ID: "22", Name: "Gate", Point: true, Visible: true}}}
			trigger := target
			trigger.Layer = "triggers"
			trigger.Objects = []tiles.MapObject{{ID: "21", Name: "Switch", Point: true, Visible: true, References: map[string]string{"gate": "22"}}}
			layer := newLayer("Triggers")
			apply := func(parent scene.NodeHandle, src *tiles.ObjectLayerSource) string {
				t.Helper()
				msg, err := a.importMapObjects(sc, parent, src, true)
				if err != nil {
					t.Fatal(err)
				}
				return msg
			}
			baseline := func() string {
				tm, _ := scene.Get[tiles.Tilemap2D](sc, layer)
				if format == "Tiled" {
					return tm.TiledImportData
				}
				return tm.LDtkImportData
			}
			if msg := apply(layer, &trigger); !strings.Contains(msg, "without a unique destination") {
				t.Fatal(msg)
			}
			first := newLayer("Main gates")
			apply(first, &target)
			apply(layer, &trigger)
			gateID := sc.ID(sc.Find(first, "Gate")).String()
			if !strings.Contains(baseline(), gateID) {
				t.Fatalf("missing resolved reference: %s", baseline())
			}
			second := newLayer("Gate copies")
			apply(second, &target)
			if msg := apply(layer, &trigger); !strings.Contains(msg, "without a unique destination") || strings.Contains(baseline(), gateID) {
				t.Fatalf("ambiguous binding: %s %s", msg, baseline())
			}
			if err := d.History.Undo(); err != nil || !strings.Contains(baseline(), gateID) {
				t.Fatalf("undo reference update: %v %s", err, baseline())
			}
		})
	}
}
