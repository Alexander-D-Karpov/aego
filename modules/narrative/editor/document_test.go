package editor

import (
	"bytes"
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
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/modules/narrative"
)

func TestDialogueDocument(t *testing.T) {
	root := t.TempDir()
	docs := document.NewManager(document.Options{Root: root})
	ed := &context.Editor{Docs: docs}
	ws := workspace.New(root, nil)
	hooks := ext.New(ext.Deps{Editor: ed, Workspace: ws, Templates: templates.New()})
	if err := hooks.Run(narrative.ID, Hook); err != nil {
		t.Fatal(err)
	}
	req := document.AssetRequest{Asset: ids.NewAssetID(), Path: "assets/answer.aedialogue", Kind: asset.ArtDialogue}
	path := docs.Abs(req.Path)
	if err := document.WriteAtomic(path, []byte(starter)); err != nil {
		t.Fatal(err)
	}
	doc, err := docs.OpenAsset(req)
	if err != nil {
		t.Fatal(err)
	}
	if !ws.Has("asset.document/"+req.Asset.String()) || doc.Source == nil || doc.Handler != handlerID {
		t.Fatal("dialogue tab missing")
	}
	view := &graphView{doc: doc, ed: ed}
	view.refresh()
	if view.issue != nil || len(view.cards) != 4 {
		t.Fatal(view.issue)
	}
	area := mathx.Rect{W: 720, H: 350}
	view.fit(area)
	for i := range view.cards {
		if !area.Contains(view.bounds(area, i).Center()) {
			t.Fatal("node outside fit", view.cards[i])
		}
	}
	old := view.rev
	if err = view.edit("answer", func(n *aetext.Node) {
		n.Label = "Решение"
		n.SetField("position", aetext.List(aetext.Int(120), aetext.Int(-11)))
	}); err != nil || !doc.Dirty() || !doc.CanUndo() {
		t.Fatal(err)
	}
	if err = view.edit("answer", func(n *aetext.Node) { n.Label = "late" }); err == nil {
		t.Fatal("late edit committed")
	}
	view.refresh()
	card := view.cards[view.index["answer"]]
	if card.title != "Решение" || card.pos.Y != -11 || len(card.outs) != 3 {
		t.Fatal(card)
	}
	if err = view.edit("answer", func(n *aetext.Node) { n.Blocks = nil }); err == nil {
		t.Fatal("empty choice")
	}
	after, rev, err := doc.Binding.PreviewSnapshot()
	if err != nil || rev != view.rev || doc.Binding.PreviewCurrent(old) {
		t.Fatal("bad revision", err)
	}
	if disk, err := os.ReadFile(path); err != nil || string(disk) != starter {
		t.Fatal("autosaved", err)
	}
	parsed, err := dialogue.Parse(after, path)
	if err != nil {
		t.Fatal(err)
	}
	run, err := parsed.Graph().Start("start", 1, 1, 0)
	if err != nil || run.Count() != 2 {
		t.Fatal(err)
	}
	if err = run.Choose(run.Ticket(), "no"); err != nil || run.Result() != "decline" {
		t.Fatal(err)
	}
	if err = doc.Binding.Undo(); err != nil || doc.Dirty() || doc.Binding.PreviewCurrent(rev) {
		t.Fatal("undo", err)
	}
	if err = doc.Binding.Redo(); err != nil || !bytes.Equal(after, doc.Source.Code.Bytes()) {
		t.Fatal("redo", err)
	}
	if err = docs.SaveAsset(doc); err != nil || doc.Dirty() {
		t.Fatal("save", err)
	}
	view.refresh()
	if err = docs.CloseAsset(req.Asset, false); err != nil {
		t.Fatal(err)
	}
	if err = view.edit("answer", func(n *aetext.Node) { n.Label = "late" }); err == nil {
		t.Fatal("edited closed document")
	}
	doc, err = docs.OpenAsset(req)
	if err != nil || !bytes.Equal(after, doc.Source.Code.Bytes()) {
		t.Fatal("restore", err)
	}
}
