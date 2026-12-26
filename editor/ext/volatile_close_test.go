package ext

import (
	"bytes"
	"os"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/workspace"
)

func TestAudioDocumentCloseKeepsHiddenHistoryUntilDiscard(t *testing.T) {
	r, deps := setup(t)
	ed := deps.Editor
	ed.Docs = document.NewManager(document.Options{Root: t.TempDir()})
	if err := r.Run("audio", func(r *Registry) error {
		return r.DocumentHandler(document.Handler{ID: "audio.test", Kinds: []asset.ArtifactKind{asset.ArtAudio},
			Capabilities: document.View | document.EditMetadata, Open: r.DocumentView(nil)})
	}); err != nil {
		t.Fatal(err)
	}
	const path = "assets/clip.wav"
	source, metadata := []byte("synthetic audio source"), []byte("saved metadata\n")
	if err := document.WriteAtomic(ed.Docs.Abs(path), source); err != nil {
		t.Fatal(err)
	}
	if err := document.WriteAtomic(ed.Docs.Abs(path+".meta"), metadata); err != nil {
		t.Fatal(err)
	}
	d, err := ed.Docs.OpenAsset(document.AssetRequest{Asset: ids.AssetID{Lo: 92}, Path: path, Kind: asset.ArtAudio})
	if err != nil || d.Metadata == nil {
		t.Fatal("cannot open audio document", err)
	}
	text := d.Metadata
	if err := text.Code.AttachVolatile(); err != nil {
		t.Fatal(err)
	}
	if changed, err := text.Code.ReplaceVolatile(text.Code.Rev(), []byte("private audio edit")); err != nil || !changed || !text.Code.Undo() {
		t.Fatal("cannot prepare clean audio with hidden redo", err)
	}
	journal := text.Code
	release := text.RetainView()
	id := "asset.document/" + d.Asset.String()
	panel, ok := deps.Workspace.Panel(id)
	if !ok || d.Dirty() {
		t.Fatal("audio panel or clean history fixture is missing")
	}
	panel.(workspace.Closer).RequestClose()
	// Cancel keeps the clean current value and its hidden redo branch.
	for _, q := range ed.TakeQuestions() {
		q.Then(len(q.Buttons) - 1)
	}
	if !deps.Workspace.Has(id) || ed.Docs.AssetDocument(d.Asset) != d || text.Code != journal || !journal.CanRedo() {
		t.Fatal("normal close lost hidden audio history or its document view")
	}
	if !journal.Redo() || !journal.VolatileDirty() {
		t.Fatal("hidden audio edit cannot be recovered from the shared journal")
	}
	if err := ed.SaveAsset(d); err == nil {
		t.Fatal("unsupported Save accepted structured audio changes")
	}
	panel.(workspace.Closer).RequestClose()
	questions := ed.TakeQuestions()
	if len(questions) != 1 || len(questions[0].Buttons) != 2 || !questions[0].SafeChoice {
		t.Fatal("dirty audio close did not ask for a user decision")
	}
	questions[0].Then(1)
	if !deps.Workspace.Has(id) || text.Code != journal || !journal.VolatileDirty() {
		t.Fatal("cancel lost the audio document")
	}
	panel.(workspace.Closer).RequestClose()
	questions = ed.TakeQuestions()
	if len(questions) != 1 {
		t.Fatal("audio discard did not require a user decision")
	}
	questions[0].Then(0)
	if deps.Workspace.Has(id) || ed.Docs.AssetDocument(d.Asset) != nil || ed.Docs.Script(text.Path) != text ||
		text.Code == journal || text.Code.HasVolatileHistory() {
		t.Fatal("explicit discard failed to reset the shared Code view")
	}
	if got, err := os.ReadFile(ed.Docs.Abs(path)); err != nil || !bytes.Equal(got, source) {
		t.Fatal("audio close changed the source", err)
	}
	if got, err := os.ReadFile(ed.Docs.Abs(path + ".meta")); err != nil || !bytes.Equal(got, metadata) {
		t.Fatal("audio close changed metadata", err)
	}
	release()
	ed.Docs.CloseScript(text)
}

func TestAudioCleanHistoryCloseRequiresCurrentExplicitDiscard(t *testing.T) {
	for _, branch := range []string{"undo", "redo"} {
		for _, decision := range []string{"cancel", "discard", "changed", "reopened", "renamed", "bound"} {
			t.Run(branch+"/"+decision, func(t *testing.T) {
				r, deps := setup(t)
				ed := deps.Editor
				ed.Docs = document.NewManager(document.Options{Root: t.TempDir()})
				if err := r.Run("audio", func(r *Registry) error {
					return r.DocumentHandler(document.Handler{ID: "audio.test", Kinds: []asset.ArtifactKind{asset.ArtAudio},
						Capabilities: document.View | document.EditMetadata, Open: r.DocumentView(nil)})
				}); err != nil {
					t.Fatal(err)
				}
				const path = "assets/clip.wav"
				source, metadata := []byte("synthetic audio source"), []byte("saved metadata\n")
				if err := document.WriteAtomic(ed.Docs.Abs(path), source); err != nil {
					t.Fatal(err)
				}
				if err := document.WriteAtomic(ed.Docs.Abs(path+".meta"), metadata); err != nil {
					t.Fatal(err)
				}
				req := document.AssetRequest{Asset: ids.AssetID{Lo: 93}, Path: path, Kind: asset.ArtAudio}
				d, err := ed.Docs.OpenAsset(req)
				if err != nil || d.Metadata == nil {
					t.Fatal("cannot open audio document", err)
				}
				journal := d.Metadata.Code
				if err := journal.AttachVolatile(); err != nil {
					t.Fatal(err)
				}
				if changed, err := journal.ReplaceVolatile(journal.Rev(), []byte("private audio edit")); err != nil || !changed {
					t.Fatal("cannot prepare audio edit", err)
				}
				if branch == "undo" {
					if changed, err := journal.ReplaceVolatile(journal.Rev(), nil); err != nil || !changed {
						t.Fatal("cannot prepare hidden undo", err)
					}
				} else if !journal.Undo() {
					t.Fatal("cannot prepare hidden redo")
				}
				panelID := "asset.document/" + d.Asset.String()
				panel, ok := deps.Workspace.Panel(panelID)
				if !ok || d.Dirty() || !journal.HasVolatileHistory() {
					t.Fatal("clean history fixture is missing")
				}
				panel.(workspace.Closer).RequestClose()
				// Repeated close gestures must not create multiple pending decisions.
				panel.(workspace.Closer).RequestClose()
				questions := ed.TakeQuestions()
				if len(questions) != 1 || len(questions[0].Buttons) != 2 || !questions[0].SafeChoice {
					t.Fatal("clean structured history needs an explicit discard/cancel decision")
				}
				switch decision {
				case "cancel":
					questions[0].Then(1)
				case "discard":
					questions[0].Then(0)
				case "changed":
					if changed, err := journal.ReplaceVolatile(journal.Rev(), []byte("newer audio edit")); err != nil || !changed {
						t.Fatal("cannot prepare later edit", err)
					}
					questions[0].Then(0)
				case "renamed":
					d.Metadata.Path += ".other"
					questions[0].Then(0)
				case "bound":
					d.Binding.Model = &struct{}{}
					questions[0].Then(0)
				case "reopened":
					if err := ed.Docs.CloseAsset(d.Asset, true); err != nil {
						t.Fatal("cannot simulate explicit close", err)
					}
					d, err = ed.Docs.OpenAsset(req)
					if err != nil || d.Metadata == nil || d.Metadata.Code == journal {
						t.Fatal("cannot reopen a new document with the same asset ID", err)
					}
					journal = d.Metadata.Code
					if err := journal.AttachVolatile(); err != nil {
						t.Fatal(err)
					}
					if changed, err := journal.ReplaceVolatile(journal.Rev(), []byte("new document edit")); err != nil || !changed {
						t.Fatal("cannot prepare reopened edit", err)
					}
					questions[0].Then(0)
				}
				if decision == "discard" {
					if ed.Docs.AssetDocument(req.Asset) != nil || deps.Workspace.Has(panelID) {
						t.Fatal("explicit discard did not close the asset")
					}
				} else if ed.Docs.AssetDocument(req.Asset) != d || !deps.Workspace.Has(panelID) ||
					d.Metadata.Code != journal || !journal.HasVolatileHistory() {
					t.Fatal("canceled or stale confirmation lost the current journal")
				}
				if got, err := os.ReadFile(ed.Docs.Abs(path)); err != nil || !bytes.Equal(got, source) {
					t.Fatal("close changed the source", err)
				}
				if got, err := os.ReadFile(ed.Docs.Abs(path + ".meta")); err != nil || !bytes.Equal(got, metadata) {
					t.Fatal("close changed the metadata", err)
				}
			})
		}
	}
}
