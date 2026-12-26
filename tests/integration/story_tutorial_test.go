package integration

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	a "go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
)

// Recreate the tutorial with the starter project ID, scene, camera and sprite.
func TestStoryFromNewProject(t *testing.T) {
	recreateStory(t, filepath.Join(t.TempDir(), "beacon"), filepath.Join("..", "..", "examples", "last-signal"))
}

func recreateStory(t *testing.T, dir, src string) (string, string) {
	t.Helper()
	p, err := projects.Create(projects.Options{Dir: dir, Template: projects.Template2D})
	if err != nil {
		t.Fatal(err)
	}
	original := p.MainScene
	for _, name := range []string{"assets", "scripts/radio"} {
		if err := os.CopyFS(filepath.Join(dir, name), os.DirFS(filepath.Join(src, name))); err != nil {
			t.Fatal(err)
		}
	}
	reference, err := project.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"audio.mixer", "input"} {
		p.SetBlock(reference.Block(name).Clone())
	}
	p.Window.AllowRecording = true
	p.Window.DirectTouch = true
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	read := func(root, name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	parse := func(name string, data []byte) *a.Node {
		t.Helper()
		doc, err := a.Parse(data, name)
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	relabel := func(data []byte) []byte {
		return bytes.ReplaceAll(data, []byte("signal.radio."), []byte("beacon.radio."))
	}
	write("scenes/yard.aescene", relabel(read(src, "scenes/yard.aescene")))
	write("scenes/yard.aescene.meta", read(src, "scenes/yard.aescene.meta"))
	const main = "scenes/main.aescene"
	target := parse(main, read(dir, main))
	camera, sprite := target.Blocks[0], target.Blocks[1]
	view := camera.Block("component", "engine.Camera2D")
	view.SetField("zoom", a.Int(48))
	view.SetField("mask", a.Int(1))
	view.SetField("clearColor", a.Color(0x0a141dff))
	view.SetField("scale", a.Ident("fitVirtual"))
	view.SetField("virtual", a.List(a.Int(960), a.Int(540)))
	sprite.Attrs = []a.Field{{Name: "name", Value: a.String("Operator")}, {Name: "layers", Value: a.Int(2)}}
	sprite.Block("transform", "").SetField("position", a.List(a.Float32(-3.8), a.Float32(.15)))
	render := sprite.Block("component", "engine.SpriteRenderer")
	render.SetField("sprite", a.AssetRef("15d10000000000000000000000000003"))
	render.SetField("size", a.List(a.Float32(3.44), a.Float32(3.44)))
	render.SetField("layer", a.Int(1))
	render.SetField("order", a.Int(3))
	render.SetField("tint", a.Color(0xffffffff))
	airlockID, handleID, doorID := ids.NewNodeID(), ids.NewNodeID(), ids.NewNodeID()
	added := parse(main, []byte(fmt.Sprintf(`scene version=1 {
  node %[1]q name="Airlock" layers=2 {
    component "engine.Camera2D" { zoom=48 mask=2 clearColor=#0b1b27ff scale=fitVirtual virtual=[960,540] active=false }
    node %[7]q name="Outer frame" layers=2 {
      transform { position=[3,0] }
      component "engine.SpriteRenderer" { layer=1 sprite=asset("ae900000000000000000000000000010") size=[3.08,4.5] tint=#142a39ff order=0 }
    }
    node %[8]q name="Signal inside" layers=2 {
      transform { position=[3,0] }
      component "engine.SpriteRenderer" { layer=1 sprite=asset("ae900000000000000000000000000010") size=[2.4,3.9] tint=#55ead1ff order=2 }
    }
    node %[2]q name="Handle" layers=2 {
      transform { position=[-0.66,0.5] }
      component "engine.SpriteRenderer" { layer=1 sprite=asset("ae900000000000000000000000000010") size=[0.25,1.25] tint=#63e2ceff }
    }
    node %[3]q name="Door" layers=2 {
      transform { position=[3,0] }
      component "engine.SpriteRenderer" { layer=1 sprite=asset("ae900000000000000000000000000010") size=[2.5,4] tint=#276174ff order=3 }
      component "physics.Body2D" { type=static }
      component "physics.BoxCollider2D" { size=[2.5,4] }
    }
  }
  node %[4]q name="Receiver" {
    component "gameui.UIRoot" { document=asset("15000000000000000000000000000002") player=-1 }
    component "tiles.SceneInstance" { scene=asset("15200000000000000000000000000101") instanceID="east" loadMode=onDemand keepLoaded=true }
    component "engine.Script" {
      script "beacon.radio.Receiver" enabled=true {
        Contact=asset("15000000000000000000000000000005")
        Repairs=asset("15000000000000000000000000000006")
        Score=asset("15f20000000000000000000000000005")
        Approach=asset("15e10000000000000000000000000002")
        Opening=asset("15e10000000000000000000000000001")
        Desk=node(%[5]q) Operator=node(%[6]q)
        Airlock=node(%[1]q) Handle=node(%[2]q) Door=node(%[3]q)
      }
    }
  }
}`, airlockID.String(), handleID.String(), doorID.String(), ids.NewNodeID().String(), camera.Label, sprite.Label,
		ids.NewNodeID().String(), ids.NewNodeID().String())))
	airlock, receiver := added.Blocks[0], added.Blocks[1]
	airlock.Blocks = append(airlock.Blocks, sprite)
	target.Blocks = []*a.Node{camera, airlock, receiver}
	write(main, a.Write(target))

	const film = "assets/airlock.aesequence"
	timeline := parse(film, read(dir, film))
	for _, marker := range timeline.Blocks {
		if group, _ := marker.Field("group"); marker.Head == "marker" && group.Str == "openGate" {
			marker.SetField("at", a.Int(123480000))
		}
	}
	write(film, a.Write(timeline))
	reopened, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.MainScene != original || reopened.MainScene == reference.MainScene || reopened.Module != "beacon" || !reopened.Window.AllowRecording || !reopened.Window.DirectTouch {
		t.Fatal("lost project identity or settings")
	}
	var diag bytes.Buffer
	if err := projects.Verify(reopened, &diag); err != nil {
		t.Fatal(err, diag.String())
	}
	for _, mode := range []string{"intro", "skip", "crew", "restore", "boundaries"} {
		t.Run(mode, func(t *testing.T) {
			playRelayPanel(t, mode, dir, 7*media.Second/4)
		})
	}
	return receiver.Label, reopened.MainScene.String()
}
