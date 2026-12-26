package editor

import (
	"bytes"
	"os"
	"testing"
	"time"

	"go.akarpov.ru/aego/editor/core/document"
)

func TestGraphSourceAfterReload(t *testing.T) {
	v, _ := graphDocuments(t)
	docs, tab := v.ed.Docs, v.doc
	b := &tab.Binding
	src, err := docs.OpenScript(tab.Path)
	if err != nil || src != tab.Source {
		t.Fatal("source not shared", err)
	}
	defer src.RetainView()()
	before := b.PreviewRevision()
	changed := bytes.Replace(b.PreviewSource(), []byte("dialogue.accept"), []byte("other.accept"), 1)
	if err = document.WriteAtomic(docs.Abs(src.Path), changed); err != nil {
		t.Fatal(err)
	}
	if err = docs.ReloadScript(src); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	text, _ := v.parsed.Blocks[v.index["answer"]].Blocks[0].Field("text")
	if text.Str != "other.accept" || b.PreviewCurrent(before) || !bytes.Equal(b.PreviewSource(), changed) || b.PreviewRevision() != src.Code.Rev() {
		t.Fatal("graph, preview or edit token still refers to the old file", text.Str)
	}
	if err = b.ApplySource(before, []byte(starter)); err == nil {
		t.Fatal("a form captured before reload overwrote the file")
	}
	if err = b.ApplySource(v.rev, []byte(starter)); err != nil || !tab.CanUndo() {
		t.Fatal("new edit not in active journal", err)
	}
	if err = b.Undo(); err != nil || !bytes.Equal(src.Code.Bytes(), changed) || !tab.CanRedo() {
		t.Fatal("undo did not restore reloaded source", err)
	}
	if err = b.Redo(); err != nil || !bytes.Equal(src.Code.Bytes(), []byte(starter)) {
		t.Fatal("redo", err)
	}
}

func TestGraphRecoveryConflict(t *testing.T) {
	for _, choice := range []string{"keep", "reload"} {
		t.Run(choice, func(t *testing.T) {
			v, peer := graphDocuments(t)
			docs, tab := v.ed.Docs, v.doc
			req := document.AssetRequest{Path: tab.Path, Asset: tab.Asset, Kind: tab.Kind}
			src, err := docs.OpenScript(tab.Path)
			if err != nil || src != tab.Source {
				t.Fatal(err)
			}
			defer src.RetainView()()
			v.panel.draft = draft{"yes", "text", "local.answer", v.rev}
			v.applyDraft()
			if v.editErr != nil || !tab.Dirty() || peer.doc.Dirty() {
				t.Fatal("edit leaked", v.editErr)
			}
			local := bytes.Clone(src.Code.Bytes())
			if n, err := docs.WriteRecovery(); err != nil || n != 1 {
				t.Fatal(n, err)
			}
			ext := bytes.Replace([]byte(starter), []byte("dialogue.accept"), []byte("external.answer"), 1)
			full := docs.Abs(tab.Path)
			if err := document.WriteAtomic(full, ext); err != nil {
				t.Fatal(err)
			}
			later := time.Now().Add(time.Minute)
			if err := os.Chtimes(full, later, later); err != nil {
				t.Fatal(err)
			}
			if _, conflicts := docs.CheckExternalScripts(); len(conflicts) != 1 || conflicts[0] != src || docs.SaveAsset(tab) == nil {
				t.Fatal("unreported conflict")
			}
			// Simulate reopening the project after an unclean exit.
			reopened := graphEditor(t, docs.Abs(".")).Docs
			copies := reopened.FindScriptRecovery()
			if len(copies) != 1 || copies[0].Path != req.Path {
				t.Fatal("newer source hid the unsaved graph", copies)
			}
			restored, err := reopened.RestoreScriptRecovery(copies[0])
			if err != nil {
				t.Fatal(err)
			}
			next, err := reopened.OpenAsset(req)
			if err != nil || next.Asset != req.Asset || next.Source != restored || !restored.Conflict || !next.Dirty() || !bytes.Equal(next.Binding.PreviewSource(), local) {
				t.Fatal("lost identity, conflict or draft", err)
			}
			if reopened.SaveAsset(next) == nil {
				t.Fatal("automatic save overwrote external work")
			}
			if got, err := os.ReadFile(full); err != nil || !bytes.Equal(got, ext) {
				t.Fatal("external edit lost", err)
			}
			if choice == "keep" {
				reopened.KeepScript(restored)
				if err = next.Binding.Undo(); err != nil || next.Dirty() || !bytes.Equal(restored.Code.Bytes(), ext) {
					t.Fatal("undo recovery", err)
				}
				if err = next.Binding.Redo(); err != nil || !bytes.Equal(restored.Code.Bytes(), local) {
					t.Fatal("redo recovery", err)
				}
				if err = reopened.SaveAsset(next); err != nil {
					t.Fatal(err)
				}
				ext = local
			} else if err := reopened.ReloadScript(restored); err != nil {
				t.Fatal(err)
			}
			if next.Dirty() || restored.Conflict || !bytes.Equal(next.Binding.PreviewSource(), ext) {
				t.Fatal("decision did not reach both tabs")
			}
			if got, err := os.ReadFile(full); err != nil || !bytes.Equal(got, ext) {
				t.Fatal("wrong file on disk", err)
			}
			if pending, err := reopened.HasScriptRecovery(req.Path); err != nil || pending {
				t.Fatal("orphaned recovery", err)
			}
		})
	}
}
