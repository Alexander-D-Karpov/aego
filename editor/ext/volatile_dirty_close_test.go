package ext

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/workspace"
)

// These are synthetic documents in private projects; no user audio is played.
func TestAudioVolatileDirtyCloseNeedsFreshDecision(t *testing.T) {
	for _, decision := range []string{"cancel", "discard", "changed", "reopened",
		"ordinary-late-dirty-save", "ordinary-late-dirty-discard", "ordinary-late-redo-save", "ordinary-late-redo-discard"} {
		t.Run(decision, func(t *testing.T) {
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
			source, metadata := []byte("audio"), []byte("metadata\n")
			if err := document.WriteAtomic(ed.Docs.Abs(path), source); err != nil {
				t.Fatal(err)
			}
			if err := document.WriteAtomic(ed.Docs.Abs(path+".meta"), metadata); err != nil {
				t.Fatal(err)
			}
			req := document.AssetRequest{Asset: ids.AssetID{Lo: 95}, Path: path, Kind: asset.ArtAudio}
			d, err := ed.Docs.OpenAsset(req)
			if err != nil || d.Metadata == nil {
				t.Fatal("cannot open synthetic document", err)
			}
			journal := d.Metadata.Code
			ordinary := strings.HasPrefix(decision, "ordinary-late-")
			if ordinary {
				journal.ReplaceSnapshot([]byte("unsaved metadata\n"), false)
			} else {
				if err := journal.AttachVolatile(); err != nil {
					t.Fatal(err)
				}
				if changed, err := journal.ReplaceVolatile(journal.Rev(), []byte("initial edit")); err != nil || !changed {
					t.Fatal("cannot prepare dirty structured edit", err)
				}
			}
			panelID := "asset.document/" + d.Asset.String()
			panel, ok := deps.Workspace.Panel(panelID)
			if !ok || !d.Dirty() {
				t.Fatal("missing dirty document view")
			}
			panel.(workspace.Closer).RequestClose()
			questions := ed.TakeQuestions()
			if ordinary {
				if len(questions) != 1 || len(questions[0].Buttons) != 3 {
					t.Fatal("ordinary text should still use its normal close question")
				}
				if err := journal.AttachVolatile(); err != nil {
					t.Fatal(err)
				}
				if changed, err := journal.ReplaceVolatile(journal.Rev(), []byte("late edit")); err != nil || !changed {
					t.Fatal("cannot prepare later structured work", err)
				}
				if strings.Contains(decision, "-redo-") && !journal.Undo() {
					t.Fatal("cannot prepare hidden late redo")
				}
				choice := 1
				if strings.HasSuffix(decision, "-save") {
					choice = 0
				}
				questions[0].Then(choice)
			} else {
				if len(questions) != 1 || len(questions[0].Buttons) != 2 || !questions[0].SafeChoice {
					t.Fatal("dirty structured work needs an explicit safe discard/cancel decision")
				}
				switch decision {
				case "cancel":
					questions[0].Then(1)
				case "discard":
					questions[0].Then(0)
				case "changed":
					if changed, err := journal.ReplaceVolatile(journal.Rev(), []byte("newer edit")); err != nil || !changed {
						t.Fatal("cannot prepare newer edit", err)
					}
					questions[0].Then(0)
				case "reopened":
					if err := ed.Docs.CloseAsset(d.Asset, true); err != nil {
						t.Fatal(err)
					}
					d, err = ed.Docs.OpenAsset(req)
					if err != nil || d.Metadata == nil || d.Metadata.Code == journal {
						t.Fatal("cannot reopen a new document", err)
					}
					journal = d.Metadata.Code
					if err := journal.AttachVolatile(); err != nil {
						t.Fatal(err)
					}
					if changed, err := journal.ReplaceVolatile(journal.Rev(), []byte("new document")); err != nil || !changed {
						t.Fatal("cannot prepare reopened document", err)
					}
					questions[0].Then(0)
				}
			}
			if decision == "discard" {
				if ed.Docs.AssetDocument(req.Asset) != nil || deps.Workspace.Has(panelID) {
					t.Fatal("explicit discard did not close")
				}
			} else if ed.Docs.AssetDocument(req.Asset) != d || !deps.Workspace.Has(panelID) || d.Metadata.Code != journal ||
				!journal.HasVolatileHistory() {
				t.Fatal("stale or canceled decision lost newer structured work")
			}
			if got, err := os.ReadFile(ed.Docs.Abs(path)); err != nil || !bytes.Equal(got, source) {
				t.Fatal("close changed source", err)
			}
			if got, err := os.ReadFile(ed.Docs.Abs(path + ".meta")); err != nil || !bytes.Equal(got, metadata) {
				t.Fatal("close changed metadata", err)
			}
		})
	}
}
