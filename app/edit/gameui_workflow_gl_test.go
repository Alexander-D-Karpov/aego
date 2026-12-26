//go:build aego_gltest && linux && cgo && !aego_nonative

package edit

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/templates"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/render2d"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/platform/sdl"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/ui/dnd"
)

func TestGameUIScreenAuthoringNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := newProject(t)
	const level = "scenes/game.aescene"
	writeScene(t, p, level, func(sc *scene.Scene) {
		camera := sc.Create(sc.Root(), "Camera")
		*scene.Add[render2d.Camera2D](sc, camera) = render2d.DefaultCamera2D()
	})
	s, err := Open(p, Config{Hidden: true, NoWatch: true, Width: 1280, Height: 900, Logger: log.Nop(), OpenPath: level})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	frame := func() {
		t.Helper()
		if !s.Step() {
			t.Fatal("editor stopped")
		}
	}
	shot := func(name string) {
		t.Helper()
		var shot *image.RGBA
		var failed error
		s.Engine.CaptureFrame(func(img *image.RGBA, e error) { shot, failed = img, e })
		frame()
		if failed != nil || shot == nil || shot.Bounds().Empty() {
			t.Fatal("missing editor frame", failed)
		}
		if dir := os.Getenv("AEGO_SCREEN_SHOTS"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err = png.Encode(f, shot); err != nil {
				t.Fatal(err)
			}
		}
	}
	key := func(k input.Scancode) {
		t.Helper()
		for _, down := range []bool{true, false} {
			if !sdl.TestEditKey(k, down, false, false) {
				t.Fatal("keyboard event")
			}
			frame()
		}
	}
	for range 4 {
		frame()
	}
	ed := s.App.Context()
	doc := ed.Docs.Find(level)
	if doc == nil {
		t.Fatal("scene missing")
	}
	pal := s.App.AddPalette()
	pal.CreateNode(ids.NodeID{}, templates.Place{}, nil, nil)
	pal.Palette().SetQuery(".aeui")
	frame()
	if i := pal.Palette().Selected(); i < 0 || !strings.Contains(pal.Palette().Item(i).Label, ".aeui") {
		t.Fatal("Game screen missing from Create")
	}
	key(input.KeyEnter)
	const path = "assets/launch.aeui"
	if !sdl.TestTextInput(path) {
		t.Fatal("could not type path")
	}
	frame()
	key(input.KeyEnter)
	id, ok := s.Pipeline.Lookup(path)
	if !ok {
		n, _ := ed.LastNotice()
		t.Fatal("asset was not created", n)
	}
	d := ed.Docs.AssetDocument(id)
	if d == nil || d.Source == nil {
		t.Fatal("asset editor did not open")
	}
	source := bytes.Clone(d.Source.Code.Bytes())
	if !bytes.Contains(source, []byte("start")) {
		t.Fatal("missing button")
	}
	shot("screen")
	if err = ed.Docs.CloseAsset(id, false); err != nil {
		t.Fatal(err)
	}
	ws := s.App.Workspace()
	ws.Show(workspace.Scene)
	ws.Focus(workspace.Scene)
	for range 3 {
		frame()
	}
	const name = "launch"
	before := doc.History.Cursor()
	ed.DnD.External(dnd.Payload{Kind: context.KindAsset, Label: name, Data: context.AssetPayload{ID: id, Kind: asset.ArtUIDocument, Name: name}}, mathx.V2(635, 370))
	frame()
	frame()
	lookup := func(sc *scene.Scene) scene.NodeHandle { return sc.Find(sc.Root(), name) }
	node := lookup(doc.Scene())
	if ui, ok := scene.Get[gameui.UIRoot](doc.Scene(), node); !ok || ui.Document.ID != id || doc.History.Cursor() != before+1 {
		t.Fatal("Scene did not accept a game screen drop", node, doc.History.Cursor())
	}
	if err = doc.History.Undo(); err != nil || !lookup(doc.Scene()).IsZero() {
		t.Fatal("drop Undo", err)
	}
	if err = doc.History.Redo(); err != nil || lookup(doc.Scene()).IsZero() {
		t.Fatal("drop Redo", err)
	}
	if err = ed.Docs.Save(doc.ID); err != nil {
		t.Fatal(err)
	}
	pc := s.App.Play()
	if err = pc.Start(doc); err != nil {
		t.Fatal(err)
	}
	ws.Show(workspace.Game)
	ws.Focus(workspace.Game)
	for range 4 {
		frame()
	}
	h := gameui.Of(pc.World())
	items := h.Elements(lookup(pc.Scene()))
	if len(items) != 2 || items[1].Action != "start" || !items[1].Visible || !items[1].Interactive || items[1].Clip.W <= 0 || h.Profile().Issues != 0 {
		t.Fatal("button not active", items)
	}
	shot("play")
	pc.Stop()
	frame()
	next, err := ed.OpenAsset(id)
	if err != nil || next.Source == nil || !bytes.Equal(next.Source.Code.Bytes(), source) || doc.Dirty() {
		t.Fatal("failed to reopen unchanged screen", err)
	}
}
