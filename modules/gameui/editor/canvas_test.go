package editor

import (
	"bytes"
	presetsrc "go.akarpov.ru/aego/modules/gameui/authoring"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/templates"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
)

func screenTab(t *testing.T) (*screenView, func([]byte) *screenView) {
	t.Helper()
	dir := t.TempDir()
	docs := document.NewManager(document.Options{Root: dir})
	ed := &context.Editor{Docs: docs}
	r := ext.New(ext.Deps{Editor: ed, Workspace: workspace.New(dir, nil), Templates: templates.New()})
	if err := r.Run("gameui", Hook); err != nil {
		t.Fatal(err)
	}
	clip := &selectionCopy{}
	open := func(data []byte) *screenView {
		id := ids.NewAssetID()
		req := document.AssetRequest{Asset: id, Path: "assets/" + id.String() + ".aeui", Kind: asset.ArtUIDocument}
		if err := document.WriteAtomic(docs.Abs(req.Path), data); err != nil {
			t.Fatal(err)
		}
		d, err := docs.OpenAsset(req)
		if err != nil {
			t.Fatal(err)
		}
		v := &screenView{ed: ed, doc: d, authoring: authoring{copy: clip}}
		t.Cleanup(v.preview.Close)
		v.refresh()
		if v.problem != nil {
			t.Fatal(v.problem)
		}
		return v
	}
	data, err := presetsrc.Preset(0)
	if err != nil {
		t.Fatal(err)
	}
	return open(data), open
}

func TestCanvasLongDragTransactions(t *testing.T) {
	v, _ := screenTab(t)
	d := v.doc
	original := d.Source.Code.Bytes()
	in := &input.State{}
	ui := core.New(text.NewFont(14, 1, 16, 13))
	f := services.Frame{UI: ui, Focused: true}
	size := mathx.Vec2{X: 1420, Y: 840}
	draw := func() {
		f.Now += .016
		ui.Begin(in, size, 1)
		v.draw(&f, mathx.Rect{W: size.X, H: size.Y})
		ui.End()
		if v.problem != nil || v.errorEdit != nil {
			t.Fatalf("render %v / edit %v", v.problem, v.errorEdit)
		}
		in.BeginFrame()
	}
	draw()
	start := v.boxes[1].Bounds.Center().Add(mathx.Vec2{X: 12})
	delta := mathx.Vec2{X: v.scale, Y: v.scale * .25}
	in.ApplyMouseDown(start, input.MouseLeft)
	draw()
	if v.gesture.mode != "move" {
		t.Fatalf("missing capture, mode %q", v.gesture.mode)
	}
	end := start
	for range 100 {
		end = end.Add(delta)
		in.ApplyMouseMove(end, delta)
		draw()
		if d.Dirty() || d.CanUndo() {
			t.Fatal("published before mouse release")
		}
	}
	in.ApplyMouseUp(end, input.MouseLeft)
	draw()
	draw()
	changed := d.Source.Code.Bytes()
	if bytes.Equal(changed, original) || v.boxes[1].Bounds.Center().Sub(end).Add(mathx.Vec2{X: 12}).Len() > .1 {
		t.Fatalf("move lost %v vs %v", v.boxes[1], end)
	}
	if err := d.Binding.Undo(); err != nil || d.CanUndo() || !bytes.Equal(original, d.Source.Code.Bytes()) {
		t.Fatal("drag must be a single entry", err)
	}
	draw()
	in.ApplyMouseDown(start, input.MouseLeft)
	draw()
	in.ApplyMouseMove(end, delta)
	draw()
	in.ApplyKeyDown(input.KeyEscape, 0, 0, false)
	draw()
	in.ApplyMouseUp(end, input.MouseLeft)
	draw()
	if d.Dirty() || d.CanUndo() || !d.CanRedo() {
		t.Fatal("escape created history")
	}
	if err := d.Binding.Redo(); err != nil || !bytes.Equal(changed, d.Source.Code.Bytes()) {
		t.Fatal("redo", err)
	}
	draw()
	for section := range v.inspectorList() {
		v.section = section
		draw()
	}
	if err := v.ed.Docs.SaveAsset(d); err != nil {
		t.Fatal(err)
	}
	if err := v.ed.Docs.CloseAsset(d.Asset, false); err != nil {
		t.Fatal(err)
	}
	d2, err := v.ed.Docs.OpenAsset(document.AssetRequest{Asset: d.Asset, Path: d.Path, Kind: d.Kind})
	if err != nil || !bytes.Equal(changed, d2.Source.Code.Bytes()) {
		t.Fatal("reopen", err)
	}
}

func TestDirtyInclusionAndInspector(t *testing.T) {
	src, open := screenTab(t)
	root := src.current.Root
	base, _ := presetsrc.Preset(0)
	d, err := uidoc.Parse(base, "host.aeui")
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := d.Insert(d.Root, 1, "include", mathx.Rect{W: 260, H: 90}, func(n *aetext.Node) { n.SetField("document", aetext.AssetRef(src.doc.Asset.String())) })
	if err != nil {
		t.Fatal(err)
	}
	dst := open(next.Text())
	if !src.commit(src.current.SetRule("button", "", "hover", "fill", aetext.Color(0x123456ff))) {
		t.Fatal(src.errorEdit)
	}
	dst.refresh()
	if got := dst.tpl.Items[4].Style(uidoc.Hover, nil).Fill.SRGBA32(); got != 0x123456ff {
		t.Fatalf("stale theme %x", got)
	}
	src.refresh()
	b := uidoc.Binding{Source: "param", Target: "text", Path: "caption", Mode: "read"}
	if !src.commit(src.current.SetBinding(src.selected, 0, &b)) {
		t.Fatal(src.errorEdit)
	}
	dst.refresh()
	if len(dst.tpl.Items[4].Element.Bindings) != 1 || dst.doc.Dirty() || dst.doc.CanUndo() {
		t.Fatal("incorrect tab ownership")
	}
	if err := src.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	dst.refresh()
	if len(dst.tpl.Items[4].Element.Bindings) != 0 || dst.tpl.Items[3].Element.ID != root {
		t.Fatal("stale child after undo")
	}
	if err := src.ed.Docs.CloseAsset(src.doc.Asset, false); err == nil {
		t.Fatal("closed dirty source")
	}
	src.refresh()
	src.doc.Source.Conflict = true
	if src.edit(src.selected, "text", "discarded") == nil {
		t.Fatal("changed conflicted file")
	}
}
