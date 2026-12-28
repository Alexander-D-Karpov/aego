package export

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset/importers/scenefile"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/savegame"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
)

func TestMissingSavedChapterInstallAndRetry(t *testing.T) {
	p, err := project.Create(t.TempDir(), "Saved chapter", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, scene := range []string{"start", "chapter"} {
		writeMaterialExportSource(t, p.Root, "scenes/"+scene+".aescene", `scene version=1 { node "54494c30303300000000000000000001" name="`+scene+`" {} }`)
	}
	reg := pipeline.NewImporterRegistry()
	if err = reg.Register(scenefile.NewScene()); err != nil {
		t.Fatal(err)
	}
	pl, err := pipeline.Open(p, reg, log.Nop())
	if err != nil {
		t.Fatal(err)
	}
	defer pl.Close()
	if _, _, err = pl.Scan(); err != nil {
		t.Fatal(err)
	}
	if b, err := pl.ImportAll(); err != nil || len(b.Failed) != 0 || len(b.Retry) != 0 {
		t.Fatalf("%+v %v", b, err)
	}
	p.MainScene, _ = pl.Lookup("scenes/start.aescene")
	chapter, _ := pl.Lookup("scenes/chapter.aescene")
	for _, target := range []Target{{OS: "linux", Arch: "amd64"}, webTarget} {
		t.Run(target.String(), func(t *testing.T) {
			j := job{p: p, snap: Take(pl), t: target, profile: bundle.Release, rep: &Report{}, l: layoutFor(target, t.TempDir(), p), opt: Options{Split: true}}
			if err := j.data(); err != nil {
				t.Fatal(err)
			}
			data, v, err := player.Mount(j.l.data)
			if err != nil {
				t.Fatal(err)
			}
			v.Unmount(bundle.Scheme)
			if len(data.Packages) != 2 || data.Packages[1].ID != "level:"+chapter.String() {
				t.Fatal(data.Packages)
			}
			part := data.Packages[1]
			name := filepath.Join(j.l.data, part.Archive)
			if err := os.Rename(name, name+".waiting"); err != nil {
				t.Fatal(err)
			}
			game, err := player.Open(player.Config{Headless: true, Data: j.l.data, NoProfile: true, FrameTime: 1.0 / 60, Seed: 42, Logger: log.Nop()})
			if err != nil {
				t.Fatal(err)
			}
			defer game.Close()
			store := save.NewMemoryStore()
			game.Engine.SetService(persistence.StoreID, store)
			current := func() *savegame.Service { return savegame.Of(game.Engine.MainWorld()) }
			doc, err := current().Capture("journey")
			if err != nil {
				t.Fatal(err)
			}
			doc.Meta.Scene = chapter
			doc.Global = append(doc.Global, aetext.Field{Name: "coins", Value: aetext.Int(42)})
			raw := save.Encode(doc)
			if err := store.Write("journey", raw, nil); err != nil {
				t.Fatal(err)
			}
			load := func() {
				t.Helper()
				if err := current().Load("journey"); err != nil {
					t.Fatal(err)
				}
				current().Flush()
				for range 3 {
					if !game.Step() {
						t.Fatal(game.Engine.Err())
					}
				}
				if b, err := store.Read("journey"); err != nil || !bytes.Equal(raw, b) {
					t.Fatal("load changed saved progress", err)
				}
			}
			old := game.Scene
			load()
			if _, ok := current().Global("coins"); ok || game.Scene != old || game.SceneID() != p.MainScene {
				t.Fatal("partial load")
			}
			if err := game.LoadScene(chapter); err == nil || !strings.Contains(err.Error(), part.ID) || !strings.Contains(err.Error(), "retry") {
				t.Errorf("no recovery instructions: %v", err)
			}
			if err := os.Rename(name+".waiting", name); err != nil {
				t.Fatal(err)
			}
			load()
			got, ok := current().Global("coins")
			if game.SceneID() != chapter || !ok || got.Int != 42 {
				t.Fatal("retry did not restore the saved chapter", game.SceneID(), got, ok)
			}
		})
	}
}
