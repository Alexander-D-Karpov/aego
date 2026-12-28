package export

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/problems"
	scriptsystems "go.akarpov.ru/aego/modules/scripting/systems"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/script/bind"
	scriptruntime "go.akarpov.ru/aego/script/runtime"
	"go.akarpov.ru/aego/vfs"
)

func TestExportPublishesCompiledProjectScriptsAndKeepsUnknownDiagnostics(t *testing.T) {
	p, err := project.Create(t.TempDir(), "game", false)
	if err != nil {
		t.Fatal(err)
	}
	writeMaterialExportSource(t, p.Root, "scripts/mover.aes", `package game
@former("game.OldMover")
script Mover {
    @export var Speed float = 2
    func Ready() {
        p := node.Position()
        p.X = Speed
        node.SetPosition(p)
    }
}
`)
	writeMaterialExportSource(t, p.Root, "scenes/main.aescene", `scene version=1 {
  node "0123456789abcdef0123456789abcdef" name="Known" {
    component "engine.Script" version=1 {
      script "game.Mover" { Speed=7 }
      script "missing.NotCompiled" { Keep=true }
    }
  }
  node "0123456789abcdef0123456789abcdee" name="Former" {
    component "engine.Script" version=1 {
      script "game.OldMover" { Speed=9 }
    }
  }
}
`)
	s, closeSnapshot, err := Fresh(p)
	if err != nil {
		t.Fatal(err)
	}
	defer closeSnapshot()
	s.idx.Each(func(e *asset.Entry) {
		if e.Source == "scenes/main.aescene" {
			p.MainScene = e.ID
		}
	})
	ds := Check(p, s, "release", false)
	if Blocking(ds) != 0 {
		t.Fatalf("compiled project failed export validation: %+v", ds)
	}
	unknown := 0
	for _, d := range ds {
		if d.Code != CodeUnknown {
			continue
		}
		unknown++
		if d.Severity != problems.Warning || !strings.Contains(d.Message, "missing.NotCompiled") || d.Subject.File != "scenes/main.aescene" {
			t.Fatalf("compiled/Former script reported as unknown: %+v", d)
		}
	}
	if unknown != 1 {
		t.Fatalf("unknown script warning was lost: %+v", ds)
	}

	// Execute those same frozen bytes through the player's Link -> scene Load -> Instantiate order. Schema-only acceptance must not hide an inert script.
	sc := runPreparedScripts(t, s.idx, s.files, p.MainScene, 2)
	nodes := sc.PreOrder()
	if len(nodes) != 3 || sc.Local(nodes[1]).Position.X != 7 || sc.Local(nodes[2]).Position.X != 9 {
		t.Fatal("Ready did not apply compiled fields through known and Former script attachments")
	}
}

func TestExportRejectsMalformedCompiledScriptSchema(t *testing.T) {
	s, files, _ := preparedMaterialSnapshot(t, "", "")
	files["invalid.aesb"] = []byte("invalid compiled script")
	e := asset.Entry{ID: asset.BuiltinShaderUnlit, Kind: asset.ArtScript, Source: "scripts:fixture", Artifacts: []asset.Artifact{{Kind: asset.ArtScript, Name: "game", Path: "cache://invalid.aesb"}}}
	s.idx.Put(e)
	if ds := validate(&project.Project{}, s, false); !hasExportError(ds, CodeScripts, "cannot load the compiled script schemas") {
		t.Fatalf("invalid compiled schema was accepted: %+v", ds)
	}
}

func runPreparedScripts(t *testing.T, idx *asset.Index, files vfs.FS, start ids.AssetID, instances int) *scene.Scene {
	t.Helper()
	types, err := assembly.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	bindings := bind.New()
	if _, err := builtin.Runtime().Load(types, bindings, assembly.Options{}); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	if err := scriptsystems.Freeze(bindings, types.Schema()); err != nil {
		t.Fatal(err)
	}
	l := loader.New(nil, nil, nil)
	if err := l.Mount(idx, files); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	blobs, err := l.Scripts()
	if err != nil {
		t.Fatal(err)
	}
	mods, err := scriptruntime.DecodeAll(blobs)
	if err != nil {
		t.Fatal(err)
	}
	rt := scriptruntime.New(scriptruntime.Options{Bindings: bindings, Schema: types.Schema()})
	t.Cleanup(rt.Close)
	if err := rt.Link(mods); err != nil {
		t.Fatal(err)
	}
	source, ok := l.Scene(start)
	if !ok {
		t.Fatal("main scene artifact missing")
	}
	sc, _, err := sceneio.Load(source, "scenes/main.aescene", types, l, sceneio.LoadOptions{KeepIDs: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Instantiate(sc); err != nil {
		t.Fatal(err)
	}
	rt.Update(&engine.Context{World: engine.NewWorld("export-test"), Dt: .1, Frame: 1})
	if len(rt.Faults()) != 0 || rt.Stats().Instances != instances {
		t.Fatalf("compiled scripts did not execute: stats=%+v faults=%+v", rt.Stats(), rt.Faults())
	}
	return sc
}
