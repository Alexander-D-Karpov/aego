package export

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/importers/scenefile"
	tilesetimp "go.akarpov.ru/aego/asset/importers/tileset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/vfs"
)

func TestTilePaletteSceneAndPrefabPackedDependencies(t *testing.T) {
	p, err := project.Create(t.TempDir(), "Tile dependencies", false)
	if err != nil {
		t.Fatal(err)
	}
	first, second := ids.NewAssetID(), ids.NewAssetID()
	for i, id := range []ids.AssetID{first, second} {
		name := fmt.Sprintf("assets/set%d.aetileset", i)
		writeMaterialExportSource(t, p.Root, name, `tileset version=1 tileWidth=8 tileHeight=8 nextTileID=2 { tile id=1 { name="Stone" } }`)
		writeMaterialExportSource(t, p.Root, name+".meta", fmt.Sprintf(`meta version=1 { id=%q importer="tileset" importerVersion=1 settings {} }`, id.String()))
	}
	layer := tiles.NewTilemapLayer("Ground", tiles.DefaultGridSpec())
	layer.SetCell(tiles.CellCoord{X: -1}, tiles.CellValue{Ref: tiles.TileRef{Tileset: first, Tile: 1}})
	layer.SetCell(tiles.CellCoord{}, tiles.CellValue{Ref: tiles.TileRef{Tileset: second, Tile: 1}})
	node := fmt.Sprintf(`node "54494c30303300000000000000000001" name="Ground" {component "tiles.Tilemap2D" version=1 { tileset=asset(%q) chunkData=%q } }`, first.String(), tiles.EncodeLayerChunks(layer))
	for file, kind := range map[string]string{"scenes/main.aescene": "scene", "assets/ground.aeprefab": "prefab"} {
		writeMaterialExportSource(t, p.Root, file, kind+" version=1 {"+node+"}")
	}
	reg := pipeline.NewImporterRegistry()
	for _, imp := range []pipeline.Importer{scenefile.NewScene().WithComponentDeps(tiles.CollectTilemapDependencies), scenefile.NewPrefab().WithComponentDeps(tiles.CollectTilemapDependencies), tilesetimp.New()} {
		if err := reg.Register(imp); err != nil {
			t.Fatal(err)
		}
	}
	pl, err := pipeline.Open(p, reg, log.Nop())
	if err != nil {
		t.Fatal(err)
	}
	defer pl.Close()
	if _, _, err := pl.Scan(); err != nil {
		t.Fatal(err)
	}
	if b, err := pl.ImportAll(); err != nil || len(b.Failed) != 0 || len(b.Retry) > 0 {
		t.Fatalf("import: %+v %v", b, err)
	}
	p.MainScene, _ = pl.Lookup("scenes/main.aescene")
	prefab, _ := pl.Lookup("assets/ground.aeprefab")
	snapshot := Take(pl)
	if ds := snapshot.verifyInputs(); len(ds) > 0 {
		t.Fatalf("reference imported before its dependencies: %+v", ds)
	}
	for _, id := range []ids.AssetID{p.MainScene, prefab} {
		e, ok := pl.Entry(id)
		if !ok || len(e.Deps) != 2 || !slices.Contains(e.Deps, first) || !slices.Contains(e.Deps, second) {
			t.Fatalf("unexpected dependencies: %+v", e)
		}
	}
	for _, d := range validate(p, Take(pl), false) {
		if d.Code == tiles.CodeMissingTile {
			t.Errorf("valid palette: %s", d.Message)
		}
	}
	for _, target := range []Target{{OS: "linux", Arch: "amd64"}, webTarget} {
		t.Run(target.String(), func(t *testing.T) {
			j := job{p: p, snap: Take(pl), t: target, profile: bundle.Release, rep: &Report{}, l: layoutFor(target, t.TempDir(), p)}
			if err := j.data(); err != nil {
				t.Fatal(err)
			}
			c := j.rep.Layout
			if c == nil || c.ManifestBytes+c.Payload+c.Overhead != j.rep.DataSize || c.ArchiveBytes != c.Payload+c.Overhead || len(c.Plan.Missing) != 0 || !slices.Contains(c.Plan.Unreached, prefab) {
				t.Fatalf("unexpected composition %+v", c)
			}
			var shared, held bool
			for _, b := range c.Blocks {
				if slices.Contains(b.Owners, first.String()) && slices.Contains(b.Owners, second.String()) {
					shared = true
				}
				held = held || slices.Contains(b.Owners, prefab.String())
			}
			if !shared || !held {
				t.Fatalf("missing shared block or compatibility prefab: %+v", c.Blocks)
			}
			var game *bundle.Data
			var data *vfs.VFS
			var err error
			if target.Web() {
				var manifest []byte
				manifest, err = os.ReadFile(filepath.Join(j.l.data, bundle.ManifestFile))
				if err != nil {
					t.Fatal(err)
				}
				b := player.Bundle{Manifest: manifest, Files: map[string][]byte{}}
				for _, entry := range j.files {
					b.Files[entry.Path], err = os.ReadFile(filepath.Join(j.l.data, filepath.FromSlash(entry.Path)))
					if err != nil {
						t.Fatal(err)
					}
				}
				game, data, err = player.MountBytes(&b)
			} else {
				game, data, err = player.Mount(j.l.data)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer data.Unmount(bundle.Scheme)
			for _, id := range []ids.AssetID{first, second} {
				e, ok := game.Index.Lookup(id)
				if !ok {
					t.Fatalf("missing packed set %s", id)
				}
				a, ok := e.Artifact(asset.ArtTileSet)
				if !ok {
					t.Fatal("missing TileSet artifact")
				}
				raw, err := data.ReadFile(a.Path)
				if err != nil {
					t.Fatal(err)
				}
				doc, err := asset.DecodeTileSet(raw)
				if err != nil || doc.Tile(1) == nil {
					t.Fatalf("invalid packed TileSet: %v", err)
				}
			}
		})
	}

	path := filepath.Join(p.Root, "assets", "set1.aetileset")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	writeMaterialExportSource(t, p.Root, "assets/set1.aetileset", `tileset version=1 tileWidth=8 tileHeight=8 nextTileID=3 { tile id=2 { name="Woods" } }`)
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if ds := snapshot.verifyInputs(); len(ds) != 1 || ds[0].Subject.File != "assets/set1.aetileset" {
		t.Fatalf("same size and timestamp: %+v", ds)
	}
	if b, err := pl.Reimport(second); err != nil || len(b.Failed) != 0 {
		t.Fatalf("reimport: %+v %v", b, err)
	}
	if ds := snapshot.verifyInputs(); len(ds) == 0 {
		t.Fatal("stale snapshot accepted after reimport")
	}
	if ds := Take(pl).verifyInputs(); len(ds) > 0 {
		t.Fatalf("reimport did not refresh dependencies: %+v", ds)
	}
	warnings := 0
	for _, d := range validate(p, Take(pl), false) {
		if d.Code != tiles.CodeMissingTile {
			continue
		}
		if !strings.Contains(d.Message, second.String()) || !strings.Contains(d.Message, "tile 1,") {
			t.Errorf("wrong missing tile: %s", d.Message)
		}
		warnings++
	}
	if warnings != 2 {
		t.Fatalf("got %d missing tile warnings, want one each for the scene and prefab", warnings)
	}
}
