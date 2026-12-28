package edit

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/dock"
)

func TestCodeWorkspace(t *testing.T) {
	s, err := Open(platformerAuthoringProject(t), headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	ctx, ws := s.App.Context(), s.App.Workspace()
	scene, err := ctx.Docs.Open("scenes/main.aescene")
	if err != nil {
		t.Fatal(err)
	}
	const file, other = "scripts/player/player.aes", "scripts/shared/shared_test.aes"
	ctx.OpenScript(file, 1)
	s.Step()
	ctx.OpenScript(other, 1)
	s.Step()
	id := scripteditor.PanelID(file)
	if ctx.Docs.Script(other) == nil || ctx.Docs.Script(file) == nil {
		t.Fatal("missing script tab")
	}
	ws.Tree.DockPanel(id, ws.Tree.FindPanel(workspace.Scene), dock.SideRight)
	ctx.OpenScript(file, 1)
	s.Step()
	s.Step()
	ui := codeTestInput(s)
	ui.key(input.KeyHome, input.PrimaryMod())
	ui.text("// pending")
	doc := ctx.Docs.Script(file)
	if !doc.Dirty() || !bytes.HasPrefix(doc.Code.Bytes(), []byte("// pending")) {
		t.Fatal("cannot edit source")
	}
	text, pos := bytes.Clone(doc.Code.Bytes()), doc.Code.Cursor()
	target := mathx.Vec2{X: 2, Y: 5}
	scene.View.Camera.Position, scene.View.Camera.Zoom = target, 128
	if root, ok := ws.Tree.Node(ws.Tree.Root()); ok && root.Kind == dock.KindSplit {
		root.Ratio = .27
	}
	user, err := ws.SaveAs("Scripts and scene")
	if err != nil {
		t.Fatal(err)
	}
	want := ws.Tree.Save()
	ui.key(input.Key2, input.PrimaryMod())
	s.Step()
	if ws.Current().ID != workspace.Programming {
		t.Fatal("Programming shortcut ignored", ws.Current().ID)
	}
	if _, ok := ws.Tree.PanelRect(id); !ok || !ws.Tree.Has(scripteditor.PanelID(other)) {
		t.Fatal("Programming lost the current script or its sibling", ws.Tree.Panels())
	}
	if !ws.Switch(user) || !bytes.Equal(want, ws.Tree.Save()) {
		t.Fatal("saved split changed")
	}
	s.Step()
	if ctx.Docs.Script(file) != doc || !doc.Dirty() || !bytes.Equal(doc.Code.Bytes(), text) || doc.Code.Cursor() != pos {
		t.Fatal("unsaved editor state lost")
	}
	if scene.View.Camera.Zoom != 128 || scene.View.Camera.Position != target {
		t.Fatal("scene view changed", scene.View.Camera)
	}
}
