//go:build aego_export_smoke && !js && !aego_nonative

package shell

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"go.akarpov.ru/aego/app/export"
	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/noise"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
)

// Exercise the production exporter with the same document produced by the history regression.
func TestNoiseBakeReleaseExports(t *testing.T) {
	if testing.Short() {
		t.Skip("builds standalone players")
	}
	engineRoot, err := projects.EngineRoot("")
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "basin")
	profile, tileSet, start := ids.NewAssetID(), ids.NewAssetID(), ids.NewAssetID()
	write := func(rel, contents string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
	}
	meta := func(id ids.AssetID, importer string) string {
		return fmt.Sprintf("meta version=1 { id=%q importer=%q importerVersion=1 settings {} }", id.String(), importer)
	}
	write(project.FileName, fmt.Sprintf("project version=1 { name=%q module=%q mainScene=asset(%q) native=false }", "Basin", "basin", start.String()))
	write("scenes/basin.aescene.meta", meta(start, "scene"))
	write("assets/field.aedata.meta", meta(profile, "data"))
	// This saved profile differs from the dirty preview that was baked.
	write("assets/field.aedata", "data version=1 type=\"noise.NoiseProfile\" { seed=9007199254740997 }")
	write("assets/basin.aetileset.meta", meta(tileSet, "tileset"))
	atlas := ids.NewAssetID()
	write("assets/colors.png.meta", meta(atlas, "texture"))
	img := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	for i, c := range []color.NRGBA{{R: 255, A: 255}, {G: 255, A: 255}, {B: 255, A: 255}} {
		img.SetNRGBA(i, 0, c)
	}
	f, err := os.Create(filepath.Join(root, "assets/colors.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	write("assets/basin.aetileset", fmt.Sprintf(`tileset version=1 tileWidth=1 tileHeight=1 nextTileID=4 {
		sources=[asset("%[1]s")]
		tile id=1 { name="Water" sprite=asset("%[1]s") region=[0,0,1,1] }
		tile id=2 { name="Land" sprite=asset("%[1]s") region=[1,0,1,1] }
		tile id=3 { name="High ground" sprite=asset("%[1]s") region=[2,0,1,1] }
	}`, atlas))
	types, expected := bakeNoiseScene(t, filepath.Join(root, "scenes"), profile, tileSet)
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	var nativeBinary string
	dirs := make(map[string]string)
	for _, target := range []string{"host", "web"} {
		out := filepath.Join(t.TempDir(), target)
		rep, err := export.Export(export.Options{Project: p, Engine: engineRoot, Target: target, Profile: bundle.Release, Out: out})
		if err != nil {
			t.Fatalf("export %s: %v, %+v", target, err, rep)
		}
		dir := filepath.Join(out, bundle.DataDir)
		if target == "host" {
			nativeBinary = filepath.Join(out, filepath.FromSlash(rep.Binary))
			if runtime.GOOS == "darwin" {
				dir = filepath.Join(filepath.Dir(nativeBinary), "..", "Resources", bundle.DataDir)
			}
		}
		dirs[target] = dir
	}
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	for target, dir := range dirs {
		t.Run(target, func(t *testing.T) {
			d, files, err := player.Mount(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer files.Unmount(bundle.Scheme)
			if d.Archive == "" {
				t.Fatal("release manifest has no game archive")
			}
			if _, err := os.Stat(filepath.Join(dir, bundle.ArtifactsDir)); !os.IsNotExist(err) {
				t.Fatalf("release still depends on loose artifacts: %v", err)
			}
			entry, ok := d.Index.Lookup(start)
			if !ok || !slices.Contains(entry.Deps, profile) || !slices.Contains(entry.Deps, tileSet) {
				t.Fatalf("missing scene dependencies: %+v", entry)
			}
			l := loader.New(nil, nil, nil)
			defer l.Close()
			if err := l.Mount(d.Index, files); err != nil {
				t.Fatal(err)
			}
			raw, ok := l.Scene(start)
			if !ok {
				t.Fatal("exported start scene missing")
			}
			sc, diagnostics, err := sceneio.Load(raw, "basin", types, l, sceneio.LoadOptions{KeepIDs: true})
			if err != nil || len(diagnostics.Warnings) > 0 {
				t.Fatalf("instantiate release: %v, %+v", err, diagnostics)
			}
			tm, ok := scene.Get[tiles.Tilemap2D](sc, sc.Find(sc.Root(), "Basin"))
			if !ok || tm.NoiseProfile.ID != profile || tm.Tileset.ID != tileSet {
				t.Fatal("export lost tilemap references")
			}
			cfg, err := data.Get[noise.Config](data.NewLibrary(types.Schema(), l), profile)
			if err != nil || cfg.Seed != 9007199254740997 {
				t.Fatalf("load saved profile: %+v, %v", cfg, err)
			}
			recipe, err := tiles.DecodeElevationRecipe(tm.NoiseRecipe)
			if err != nil || recipe.Config.Seed != -9007199254740993 {
				t.Fatalf("load baked recipe: %+v, %v", recipe, err)
			}
			values, err := recipe.Generate(t.Context())
			if err != nil || !maps.Equal(expected, values) || !maps.Equal(values, tm.IntGridMap()) {
				t.Fatalf("regenerated mask differs from editor: %v", err)
			}
			rawTiles, ok := l.TileSet(tileSet)
			if !ok {
				t.Fatal("missing prepared tileset")
			}
			doc, err := asset.DecodeTileSet(rawTiles)
			if err != nil {
				t.Fatal(err)
			}
			layer := tm.LayerState()
			for cell, class := range expected {
				ref := layer.GetCell(cell).Ref
				if _, _, ok := doc.ResolveTile(ref.Tile); !ok || ref.Tileset != tileSet || int32(ref.Tile) != class {
					t.Fatalf("cell %v has %v, want prepared tile %d", cell, ref, class)
				}
			}
		})
	}
	cmd := exec.CommandContext(t.Context(), nativeBinary, "--headless", "--frames", "10")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run source-free native release: %v\n%s", err, out)
	}

	// Send only the editor oracle to the browser probe.
	minX, minY, maxX, maxY := int32(1<<31-1), int32(1<<31-1), int32(-1<<31), int32(-1<<31)
	for cell := range expected {
		minX, minY = min(minX, cell.X), min(minY, cell.Y)
		maxX, maxY = max(maxX, cell.X), max(maxY, cell.Y)
	}
	rows := make([][]int32, maxY-minY+1)
	for y := range rows {
		rows[y] = make([]int32, maxX-minX+1)
		for x := range rows[y] {
			rows[y][x] = expected[tiles.CellCoord{X: minX + int32(x), Y: minY + int32(y)}]
		}
	}
	matrix, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	webRoot := filepath.Dir(dirs["web"])
	srv := httptest.NewServer(http.FileServer(http.Dir(webRoot)))
	defer srv.Close()
	probe := exec.CommandContext(t.Context(), "node", filepath.Join(engineRoot, "tools", "websmoke", "noise-bake.mjs"), srv.URL, string(matrix))
	if out, err := probe.CombinedOutput(); err != nil {
		t.Fatalf("browser release: %v\n%s", err, out)
	} else {
		t.Logf("%s", out)
	}
}
