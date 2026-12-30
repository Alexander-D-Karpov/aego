package export

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
)

func prefabCallLine(t *testing.T, root, file string) int {
	t.Helper()
	src, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		t.Fatal(err)
	}
	const call = "scene.PrefabOr("
	prefix, suffix, ok := strings.Cut(string(src), call)
	if !ok || strings.Contains(suffix, call) {
		t.Fatalf("expected one %s in %s", call, file)
	}
	return 1 + strings.Count(prefix, "\n")
}

func TestPackagedPrefabPaths(t *testing.T) {
	p, err := project.Create(t.TempDir(), "Game", false)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) { writeMaterialExportSource(t, p.Root, name, body) }
	write("scripts/choose.aes", `package game
import "aego/scene"
script Choose {
 @export var Name string = "orchard"
 func Ready() {
  room := scene.PrefabOr(Name + ".aeprefab", "prefabs/rooms", "prefabs/start.aeprefab")
  scene.Instantiate(room, nil)
 }
}
`)
	write("scenes/main.aescene", `scene version=1 {
 node "11111111111111111111111111111111" name="A" {
 component "engine.Script" version=1 { script "game.Choose" {} }
 }
 node "22222222222222222222222222222222" name="B" {
 component "engine.Script" version=1 { script "game.Choose" { Name="missing" } }
 }
}`)
	for i, name := range []string{"rooms/orchard", "start", "rooms2/spare"} {
		write("prefabs/"+name+".aeprefab", fmt.Sprintf(`prefab version=1 {
 node "%032x" name="%s" {}
}`, i+10, filepath.Base(name)))
	}
	snap, closeSnapshot, err := Fresh(p)
	if err != nil {
		t.Fatal(err)
	}
	closeSnapshot = sync.OnceFunc(closeSnapshot)
	t.Cleanup(closeSnapshot)
	snap.idx.Each(func(e *asset.Entry) {
		if e.Kind == asset.ArtScene {
			p.MainScene = e.ID
		}
	})
	if err = p.Save(); err != nil {
		t.Fatal(err)
	}
	opt := Options{Project: p, Snapshot: snap, CheckOnly: true, Profile: bundle.Release, Target: "web", Out: filepath.Join(t.TempDir(), "game"), TrimPrefabs: true}
	line := prefabCallLine(t, p.Root, "scripts/choose.aes")
	checkError := func(text string) {
		t.Helper()
		r, err := Export(opt)
		if err == nil || r == nil || !r.Blocked || !slices.ContainsFunc(r.Issues, func(i Issue) bool {
			return i.Code == CodeMissing && strings.HasSuffix(i.File, "choose.aes") && i.Line == line && strings.Contains(i.Message, text)
		}) {
			t.Fatalf("expected %q in choose.aes:%d, got %v %+v", text, line, err, r)
		}
		if _, err := os.Stat(opt.Out); !os.IsNotExist(err) {
			t.Fatal("preflight touched destination")
		}
	}
	checkError("--prefab-folders")
	opt.PrefabFolders = "prefabs/rooms"
	if r, err := Export(opt); err != nil || r.Blocked {
		t.Fatalf("declared: %v %+v", err, r.Issues)
	}
	paths := asset.PrefabPaths(snap.idx)
	broken := *snap
	broken.idx = snap.idx.Clone()
	broken.idx.Delete(paths["prefabs/start.aeprefab"])
	opt.Snapshot = &broken
	checkError("required fallback")
	opt.TrimPrefabs = false
	checkError("required fallback")

	closeSnapshot()
	if err := os.Rename(p.Root, p.Root+"-offline"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := os.Stat(p.Root); !os.IsNotExist(err) {
			t.Error("export unexpectedly touched the authoring workspace")
		}
		if err := os.Rename(p.Root+"-offline", p.Root); err != nil {
			t.Error(err)
		}
	}()
	for _, target := range []Target{{OS: "linux", Arch: "amd64"}, webTarget} {
		for _, trim := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/trim=%v", target.String(), trim), func(t *testing.T) {
				out := t.TempDir()
				j := job{p: p, snap: snap, t: target, profile: bundle.Release, rep: &Report{}, out: out, l: layoutFor(target, out, p)}
				j.opt.TrimPrefabs = trim
				if trim {
					j.opt.PrefabFolders = "prefabs/rooms"
				}
				if ds := checkInputs(p, snap, bundle.Release, false, &j); Blocking(ds) != 0 {
					t.Fatalf("input: %+v", ds)
				}
				if err := j.data(); err != nil {
					t.Fatal(err)
				}
				game, fs := mountPreparedGame(t, &j)
				if _, exists := game.Index.Lookup(paths["prefabs/rooms2/spare.aeprefab"]); exists == trim {
					t.Fatalf("wrong selection %+v", j.rep.Prefabs)
				}
				for _, folder := range []string{"rooms/orchard", "start"} {
					id := paths["prefabs/"+folder+".aeprefab"]
					if _, ok := game.Index.Lookup(id); !ok {
						t.Fatal("missing " + folder)
					}
				}
				sc := runPreparedScripts(t, game.Index, fs, game.Game.MainScene, 2)
				var names []string
				for _, h := range sc.PreOrder() {
					names = append(names, sc.Name(h))
				}
				if !slices.Contains(names, "orchard") || !slices.Contains(names, "start") {
					t.Fatalf("spawned %v", names)
				}
				t.Logf("nodes %v packed %d bytes %s", names, j.rep.DataSize, j.rep.Hash)
			})
		}
	}
}
