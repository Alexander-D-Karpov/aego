package editor

import (
	"bytes"
	"os"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
)

func TestTranslationsUndoAndImportConflict(t *testing.T) {
	parent, _ := screenTab(t)
	ed := parent.ed
	req := document.AssetRequest{Asset: ids.NewAssetID(), Kind: asset.ArtLocales, Path: "assets/strings.aeloc"}
	table := &locales.Table{Version: 1, Default: "en", Languages: []locales.Language{{Tag: "en"}, {Tag: "ru"}}}
	if err := table.Add("menu", "go", "", "Start"); err != nil {
		t.Fatal(err)
	}
	if err := table.Set(0, "ru", "other", "Играть", locales.Ready); err != nil {
		t.Fatal(err)
	}
	raw, _ := table.Write()
	if err := document.WriteAtomic(ed.Docs.Abs(req.Path), raw); err != nil {
		t.Fatal(err)
	}
	d, err := ed.Docs.OpenAsset(req)
	if err != nil || d.Handler != catalogHandler || d.Source == nil {
		t.Fatalf("open %v %+v", err, d)
	}
	v := &catalogView{ed: ed, doc: d}
	in := &input.State{}
	ui := core.New(text.NewFont(14, 1, 16, 13))
	f := services.Frame{UI: ui, Focused: true}
	for _, w := range []float32{900, 480} {
		ui.Begin(in, mathx.Vec2{X: w, Y: 500}, 1)
		v.draw(&f, mathx.Rect{W: w, H: 500})
		ui.End()
	}
	if v.problem != nil {
		t.Fatal(v.problem)
	}
	v.edit(func(t *locales.Table) error { return t.Rename(0, "start") })
	if v.issue != nil || !d.CanUndo() {
		t.Fatalf("edit %v", v.issue)
	}
	v.refresh()
	for _, key := range []string{"menu.go", "menu.start", table.Entries[0].ID} {
		if _, ok := v.table.Keys[key]; !ok {
			t.Fatal("lost key", key)
		}
	}
	if err := d.Binding.Undo(); err != nil || d.Dirty() {
		t.Fatalf("undo %v", err)
	}
	if err := d.Binding.Redo(); err != nil || !d.Dirty() {
		t.Fatalf("redo %v", err)
	}
	if err := ed.Docs.SaveAsset(d); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	saved, err := os.ReadFile(ed.Docs.Abs(req.Path))
	if err != nil || !bytes.Contains(saved, []byte("menu.go")) {
		t.Fatal("missing saved alias", err)
	}
	b, err := v.table.Export("csv", "")
	if err != nil {
		t.Fatal(err)
	}
	v.edit(func(t *locales.Table) error { return t.Set(0, "ru", "other", "Пуск", locales.Ready) })
	v.refresh()
	v.planImport("csv", bytes.ReplaceAll(b, []byte("Играть"), []byte("Начать")))
	if v.issue != nil || v.plan.Conflicts != 1 {
		t.Fatalf("expected conflict %v", v.issue)
	}
	v.applyPlan()
	if v.issue == nil || !bytes.Contains(d.Source.Code.Bytes(), []byte("Пуск")) {
		t.Fatal("overwrote conflict")
	}
}
