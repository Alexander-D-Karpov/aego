package editor

import (
	"bytes"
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

func graphDocuments(t *testing.T) (*graphView, *graphView) {
	t.Helper()
	root := t.TempDir()
	ed := graphEditor(t, root)
	docs := ed.Docs
	clip := new(clipboard)
	newDoc := func(path string) *graphView {
		req := document.AssetRequest{Asset: ids.NewAssetID(), Path: path, Kind: asset.ArtDialogue}
		if err := document.WriteAtomic(docs.Abs(req.Path), []byte(starter)); err != nil {
			t.Fatal(err)
		}
		doc, err := docs.OpenAsset(req)
		if err != nil {
			t.Fatal(err)
		}
		v := &graphView{doc: doc, ed: ed, clipboard: clip}
		v.refresh()
		if v.issue != nil {
			t.Fatal(v.issue)
		}
		return v
	}
	return newDoc("assets/relay.aedialogue"), newDoc("assets/other.aedialogue")
}

func graphEditor(t *testing.T, root string) *context.Editor {
	t.Helper()
	docs := document.NewManager(document.Options{Root: root})
	ed := &context.Editor{Docs: docs}
	ws := workspace.New(root, nil)
	hooks := ext.New(ext.Deps{Editor: ed, Workspace: ws, Templates: templates.New()})
	if err := hooks.Run(narrative.ID, Hook); err != nil {
		t.Fatal(err)
	}
	return ed
}

func TestBranchEditing(t *testing.T) {
	v, peer := graphDocuments(t)
	var first port
	ports(v.parsed.Blocks[0], func(_ *aetext.Node, p port) { first = p })
	if err := v.insert(first, "line", "radio.hail"); err != nil {
		t.Fatal(err)
	}
	if err := v.redirect(first, "leave"); err == nil {
		t.Fatal("stale port")
	}
	v.refresh()
	id := v.selected
	if len(v.cards) != 5 || v.cards[v.index[id]].kind != "line" {
		t.Fatal(v.cards)
	}
	r, err := v.graph.Start("start", 1, 1, 0)
	if err != nil || r.Text() != "radio.hail" || r.Advance(r.Ticket()) != nil || r.Phase() != dialogue.Choice {
		t.Fatal(err)
	}
	v.selectCard("answer", true)
	snapshot := v.doc.Source.Code.Bytes()
	a, b := v.cards[v.index[id]].pos, v.cards[v.index["answer"]].pos
	delta := mathx.V2(20, -30)
	if err = v.arrange(delta, "move"); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if v.cards[v.index[id]].pos != a.Add(delta) || v.cards[v.index["answer"]].pos != b.Add(delta) {
		t.Fatal("group did not move")
	}
	if err = v.doc.Binding.Undo(); err != nil || !bytes.Equal(snapshot, v.doc.Source.Code.Bytes()) {
		t.Fatal("group undo", err)
	}
	v.refresh()
	if err = v.moveOption("answer", 1, 0); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if attr(v.parsed.Blocks[v.index["answer"]].Blocks[0]) != "no" {
		t.Fatal("order")
	}
	if err = v.doc.Binding.Undo(); err != nil || !bytes.Equal(snapshot, v.doc.Source.Code.Bytes()) {
		t.Fatal("answer undo", err)
	}
	v.refresh()
	v.selectCard("stay", true)
	*v.clipboard = v.copySelection()
	if len(peer.clipboard.nodes) != 3 {
		t.Fatal("selection")
	}
	if _, err = peer.paste(*peer.clipboard, ""); err == nil || peer.doc.Dirty() {
		t.Fatal("external edge silently linked")
	}
	names, err := peer.paste(*peer.clipboard, "leave")
	if err != nil {
		t.Fatal(err)
	}
	peer.refresh()
	if len(peer.cards) != 7 || !bytes.Equal(snapshot, v.doc.Source.Code.Bytes()) {
		t.Fatal("paste changed source")
	}
	line := peer.parsed.Blocks[peer.index[names[id]]]
	ports(line, func(_ *aetext.Node, p port) {
		if p.to != names["answer"] || p.edge == "offer" {
			t.Fatal("internal remap", p)
		}
	})
	answers := peer.parsed.Blocks[peer.index[names["answer"]]]
	if attr(answers.Blocks[0]) == "yes" {
		t.Fatal("reused answer")
	}
	ports(answers.Blocks[0], func(_ *aetext.Node, p port) {
		if p.to != names["stay"] || p.edge == "accepted" {
			t.Fatal("answer remap", p)
		}
	})
	if err = peer.doc.Binding.Undo(); err != nil || peer.doc.Dirty() {
		t.Fatal("paste undo", err)
	}
	peer.refresh()
	if len(peer.cards) != 4 {
		t.Fatal("paste persisted")
	}
	if err = peer.doc.Binding.Redo(); err != nil {
		t.Fatal(err)
	}
	peer.refresh()
	if len(peer.cards) != 7 {
		t.Fatal("paste redo")
	}
}

func TestDialogueDraftAndReplay(t *testing.T) {
	v, _ := graphDocuments(t)
	v.panel.draft = draft{"yes", "text", "translated.yes", v.rev}
	v.selectCard("leave", false)
	v.applyDraft()
	v.refresh()
	if v.editErr != nil {
		t.Fatal(v.editErr)
	}
	text, _ := v.parsed.Blocks[v.index["answer"]].Blocks[0].Field("text")
	if text.Str != "translated.yes" {
		t.Fatal("lost edit on selection")
	}
	v.search = "translated"
	v.findNext()
	if v.selected != "answer" {
		t.Fatal("search")
	}
	v.panel.scenario = dialogue.Trial{Entry: "start"}
	before := v.doc.Source.Code.Bytes()
	v.replayTrial(nil)
	if v.preview == nil || v.preview.Count() != 2 {
		t.Fatal(v.editErr)
	}
	steps := v.preview.Routes()
	v.replayTrial(steps[:1])
	if v.preview.Result() != "accept" || !bytes.Equal(before, v.doc.Source.Code.Bytes()) {
		t.Fatal("preview touched the graph")
	}
	v.panel.draft = draft{"yes", "text", "too.late", v.rev}
	if err := v.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	v.applyDraft()
	if v.editErr == nil || v.doc.Dirty() {
		t.Fatal("stale draft applied")
	}
}
