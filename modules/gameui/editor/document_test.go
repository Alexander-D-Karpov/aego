package editor

import (
	"bytes"
	presetsrc "go.akarpov.ru/aego/modules/gameui/authoring"
	"os"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/templates"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/format/uidoc"
)

func TestScreenDocumentLifecycle(t *testing.T) {
	dir := t.TempDir()
	docs := document.NewManager(document.Options{Root: dir})
	ed := &context.Editor{Docs: docs}
	ws := workspace.New(dir, nil)
	r := ext.New(ext.Deps{Editor: ed, Workspace: ws, Templates: templates.New()})
	if err := r.Run("gameui", Hook); err != nil {
		t.Fatal(err)
	}
	before, err := presetsrc.Preset(0)
	if err != nil {
		t.Fatal(err)
	}
	req := document.AssetRequest{Asset: ids.NewAssetID(), Path: "assets/test.aeui", Kind: asset.ArtUIDocument}
	if err = document.WriteAtomic(docs.Abs(req.Path), before); err != nil {
		t.Fatal(err)
	}
	d, err := docs.OpenAsset(req)
	if err != nil {
		t.Fatal(err)
	}
	if !ws.Has("asset.document/"+req.Asset.String()) || d.Source == nil || d.Handler != handlerID {
		t.Fatal("missing screen tab")
	}
	v := screenView{ed: ed, doc: d}
	v.refresh()
	if v.problem != nil {
		t.Fatal(v.problem)
	}
	button := v.selected
	if err = v.edit(button, "text", "Играть"); err != nil {
		t.Fatal(err)
	}
	if !d.Dirty() || !d.CanUndo() {
		t.Fatal("change lost")
	}
	if v.edit(button, "text", "stale") == nil {
		t.Fatal("stale edit")
	}
	v.refresh()
	if v.problem != nil || v.tpl.Items[1].Element.Text != "Играть" {
		t.Fatal("not previewing journal", v.problem)
	}
	if disk, err := os.ReadFile(docs.Abs(req.Path)); err != nil || !bytes.Equal(before, disk) {
		t.Fatal("preview changed source")
	}
	after, rev, err := d.Binding.PreviewSnapshot()
	if err != nil || !d.Binding.PreviewCurrent(rev) {
		t.Fatal(err)
	}
	if err = d.Binding.Undo(); err != nil || d.Binding.PreviewCurrent(rev) || !bytes.Equal(before, d.Source.Code.Bytes()) || d.Dirty() {
		t.Fatal("undo", err)
	}
	if err = d.Binding.Redo(); err != nil || !bytes.Equal(after, d.Source.Code.Bytes()) {
		t.Fatal("redo", err)
	}
	if err = docs.SaveAsset(d); err != nil || d.Dirty() {
		t.Fatal("save", err)
	}
	if err = docs.CloseAsset(req.Asset, false); err != nil {
		t.Fatal(err)
	}
	if v.edit(button, "text", "late") == nil {
		t.Fatal("edit after close")
	}
	d, err = docs.OpenAsset(req)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := uidoc.Parse(d.Source.Code.Bytes(), req.Path)
	if err != nil || !bytes.Equal(parsed.Text(), after) || parsed.Elements[1].ID != button {
		t.Fatal("round trip", err)
	}
	v = screenView{ed: ed, doc: d}
	v.refresh()
	initial := v.tpl.Items[1].Style(0, nil).Fill
	color := mathx.ColorRGB8(94, 33, 201)
	check := func(want mathx.Color, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		v.refresh()
		if got := v.tpl.Items[1].Style(0, nil).Fill; got.SRGBA32() != want.SRGBA32() {
			t.Fatalf("override %v, want %v", got, want)
		}
	}
	check(color, v.applyStyle(button, "fill", &color))
	check(initial, v.applyStyle(button, "fill", nil))
	check(color, d.Binding.Undo())
	check(initial, d.Binding.Undo())
	if !bytes.Equal(after, d.Source.Code.Bytes()) || d.Dirty() {
		t.Fatal("style undo lost saved checkpoint")
	}
	check(color, d.Binding.Redo())
	check(initial, d.Binding.Redo())
}

func TestScreenPresets(t *testing.T) {
	for i := range 8 {
		data, err := presetsrc.Preset(i)
		if err != nil {
			t.Fatal(i, err)
		}
		a, err := uidoc.Parse(data, "preset.aeui")
		if err != nil {
			t.Fatal(i, err)
		}
		again, err := presetsrc.Preset(i)
		if err != nil || bytes.Equal(data, again) || len(a.Dependencies) != 0 {
			t.Fatal("reused identity or required dependency", i)
		}
	}
}
