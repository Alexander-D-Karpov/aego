package ext

import (
	"os"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/workspace"
)

// Reopening an AssetID during close must preserve the new document and panel.
func TestReopenedAssetKeepsItsPanelDuringOlderClose(t *testing.T) {
	for _, when := range []string{"closed", "replaced"} {
		for _, work := range []string{"clean", "redo"} {
			t.Run(when+"/"+work, func(t *testing.T) {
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
				if err := document.WriteAtomic(ed.Docs.Abs(path), []byte("synthetic audio")); err != nil {
					t.Fatal(err)
				}
				if err := document.WriteAtomic(ed.Docs.Abs(path+".meta"), []byte("saved metadata\n")); err != nil {
					t.Fatal(err)
				}
				req := document.AssetRequest{Asset: ids.AssetID{Lo: 96}, Path: path, Kind: asset.ArtAudio}
				old, err := ed.Docs.OpenAsset(req)
				if err != nil || old.Metadata == nil {
					t.Fatal("cannot open original document", err)
				}
				if when == "replaced" {
					journal := old.Metadata.Code
					if err := journal.AttachVolatile(); err != nil {
						t.Fatal(err)
					}
					if changed, err := journal.ReplaceVolatile(journal.Rev(), []byte("old private work")); err != nil || !changed || !journal.Undo() {
						t.Fatal("cannot prepare original hidden history", err)
					}
				}
				panelID := "asset.document/" + req.Asset.String()
				oldPanel, ok := deps.Workspace.Panel(panelID)
				if !ok {
					t.Fatal("original panel is missing")
				}
				group := deps.Workspace.Tree.FindPanel(panelID)
				if group == 0 || deps.Workspace.Focused() != panelID {
					t.Fatal("original document has no focused dock")
				}
				playing, stops := false, 0
				ed.AssetPlayers = map[string]context.AssetPlayer{string(asset.ArtAudio): {
					Playing: func(*context.Editor) ids.AssetID {
						if playing {
							return req.Asset
						}
						return ids.AssetID{}
					},
					Stop: func(*context.Editor) { stops++; playing = false },
				}}
				called := false
				var reopened *document.AssetDocument
				unsub := ed.Docs.Subscribe(func(event document.Event) {
					match := when == "closed" && event.Kind == document.EvClosed && event.Doc == old.ID ||
						when == "replaced" && event.Kind == document.EvScriptReplaced && event.Doc == old.Metadata.ID
					if called || !match {
						return
					}
					called = true
					if when == "replaced" {
						if err := ed.Docs.CloseAsset(req.Asset, false); err != nil {
							t.Fatal("cannot close original inside replacement callback", err)
						}
					}
					var err error
					reopened, err = ed.Docs.OpenAsset(req)
					if err != nil || reopened == old || reopened.Metadata == nil {
						t.Fatal("cannot reopen document during old close", err)
					}
					if work == "redo" {
						journal := reopened.Metadata.Code
						if err := journal.AttachVolatile(); err != nil {
							t.Fatal(err)
						}
						if changed, err := journal.ReplaceVolatile(journal.Rev(), []byte("new private work")); err != nil || !changed || !journal.Undo() {
							t.Fatal("cannot prepare new hidden history", err)
						}
					}
					playing = true
				})
				defer unsub()
				oldPanel.(workspace.Closer).RequestClose()
				if when == "replaced" {
					questions := ed.TakeQuestions()
					if len(questions) != 1 || !questions[0].SafeChoice {
						t.Fatal("original history needs explicit discard")
					}
					questions[0].Then(0)
				}
				if !called || reopened == nil || ed.Docs.AssetDocument(req.Asset) != reopened {
					t.Fatal("reopened asset was not retained")
				}
				if work == "redo" && !reopened.Metadata.Code.CanRedo() {
					t.Error("new hidden history was lost")
				}
				newPanel, ok := deps.Workspace.Panel(panelID)
				if !ok {
					t.Fatal("old close removed the reopened panel")
				}
				view, ok := newPanel.(interface {
					Document() *document.AssetDocument
				})
				if !ok || view.Document() != reopened || newPanel == oldPanel {
					t.Fatal("reopened panel still refers to the old document")
				}
				if deps.Workspace.Tree.FindPanel(panelID) != group || deps.Workspace.Focused() != panelID || len(r.own("audio").panels) != 1 {
					t.Error("reopened panel changed its dock, focus or extension ownership")
				}
				if !playing || stops != 0 {
					t.Error("old close stopped the new document's preview")
				}
				// A queued old-panel close must not close its replacement.
				oldPanel.(workspace.Closer).RequestClose()
				if ed.Docs.AssetDocument(req.Asset) != reopened || !deps.Workspace.Has(panelID) {
					t.Error("stale panel closed the reopened document")
				}
				if got, err := os.ReadFile(ed.Docs.Abs(path + ".meta")); err != nil || string(got) != "saved metadata\n" {
					t.Error("close changed metadata", err)
				}
			})
		}
	}
}

// Playing or Stop callbacks may reopen a document; the old close must not stop it.
func TestReopenedAssetFromPlayerCallbackKeepsItsPanel(t *testing.T) {
	for _, when := range []string{"playing", "stop"} {
		t.Run(when, func(t *testing.T) {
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
			if err := document.WriteAtomic(ed.Docs.Abs(path), []byte("synthetic audio")); err != nil {
				t.Fatal(err)
			}
			if err := document.WriteAtomic(ed.Docs.Abs(path+".meta"), []byte("saved metadata\n")); err != nil {
				t.Fatal(err)
			}
			req := document.AssetRequest{Asset: ids.AssetID{Lo: 97}, Path: path, Kind: asset.ArtAudio}
			old, err := ed.Docs.OpenAsset(req)
			if err != nil || old.Metadata == nil {
				t.Fatal("cannot open original document", err)
			}
			id := "asset.document/" + req.Asset.String()
			oldPanel, ok := deps.Workspace.Panel(id)
			if !ok {
				t.Fatal("missing original panel")
			}
			var reopened *document.AssetDocument
			stops := 0
			open := func() {
				var err error
				reopened, err = ed.Docs.OpenAsset(req)
				if err != nil || reopened == old || reopened.Metadata == nil {
					t.Fatal("cannot reopen document in player callback", err)
				}
			}
			ed.AssetPlayers = map[string]context.AssetPlayer{string(asset.ArtAudio): {
				Playing: func(*context.Editor) ids.AssetID {
					if when == "playing" {
						open()
					}
					return req.Asset
				},
				Stop: func(*context.Editor) {
					stops++
					if when == "stop" {
						open()
					}
				},
			}}
			oldPanel.(workspace.Closer).RequestClose()
			panel, ok := deps.Workspace.Panel(id)
			view, matches := panel.(interface {
				Document() *document.AssetDocument
			})
			if reopened == nil || ed.Docs.AssetDocument(req.Asset) != reopened || !ok || !matches || view.Document() != reopened {
				t.Fatal("player callback lost the reopened document or its panel")
			}
			if when == "playing" && stops != 0 || when == "stop" && stops != 1 {
				t.Fatal("old close stopped a newer preview or skipped its own Stop", stops)
			}
		})
	}
}

func TestDocumentPanelFactoryRejectsStaleDocument(t *testing.T) {
	r, deps := setup(t)
	ed := deps.Editor
	ed.Docs = document.NewManager(document.Options{Root: t.TempDir()})
	const kind asset.ArtifactKind = "synthetic-document"
	req := document.AssetRequest{Asset: ids.AssetID{Lo: 98}, Path: "assets/blob.bin", Kind: kind}
	var open func(*document.AssetDocument) error
	var reopened *document.AssetDocument
	mutate, calls := false, 0
	if err := r.Run("test-docs", func(r *Registry) error {
		open = r.DocumentPanelFactory(func(d *document.AssetDocument) workspace.Panel {
			calls++
			if mutate {
				mutate = false
				if err := ed.Docs.CloseAsset(req.Asset, false); err != nil {
					t.Fatal("cannot close original inside factory", err)
				}
				var err error
				reopened, err = ed.Docs.OpenAsset(req)
				if err != nil || reopened == d {
					t.Fatal("cannot reopen asset inside factory", err)
				}
			}
			return &ownedDocumentPanel{doc: d, close: func() {}}
		})
		return r.DocumentHandler(document.Handler{ID: "test.binary", Kinds: []asset.ArtifactKind{kind},
			Capabilities: document.View, Open: open})
	}); err != nil {
		t.Fatal(err)
	}
	original, err := ed.Docs.OpenAsset(req)
	if err != nil {
		t.Fatal(err)
	}
	mutate = true
	if err := open(original); err == nil || reopened == nil {
		t.Fatal("factory accepted a document replaced while it ran", err)
	}
	id := "test.document/" + req.Asset.String()
	panel, ok := deps.Workspace.Panel(id)
	view, matches := panel.(interface {
		Document() *document.AssetDocument
	})
	if !ok || !matches || view.Document() != reopened || ed.Docs.AssetDocument(req.Asset) != reopened {
		t.Fatal("stale factory replaced the current panel or document")
	}
	before := calls
	if err := open(original); err == nil || calls != before {
		t.Fatal("stale document reached its panel factory", err)
	}
}
