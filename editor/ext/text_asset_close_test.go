package ext

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/workspace"
)

// A generic document view must not apply an old decision to newer text.
func TestTextAssetCloseRejectsNewerText(t *testing.T) {
	for _, choice := range []int{0, 1} {
		name := "save"
		if choice == 1 {
			name = "discard"
		}
		t.Run(name, func(t *testing.T) {
			r, deps := setup(t)
			ed := deps.Editor
			ed.Docs = document.NewManager(document.Options{Root: t.TempDir()})
			if err := r.Run("close-test", func(r *Registry) error {
				return r.DocumentHandler(document.Handler{ID: "audio.test", Kinds: []asset.ArtifactKind{asset.ArtAudio},
					Capabilities: document.View | document.EditMetadata, Open: r.DocumentView(nil)})
			}); err != nil {
				t.Fatal(err)
			}
			const path = "assets/private.wav"
			source, metadata := []byte("synthetic sound"), []byte("saved metadata\n")
			if err := document.WriteAtomic(ed.Docs.Abs(path), source); err != nil {
				t.Fatal(err)
			}
			if err := document.WriteAtomic(ed.Docs.Abs(path+".meta"), metadata); err != nil {
				t.Fatal(err)
			}
			id := ids.AssetID{Lo: 101}
			d, err := ed.Docs.OpenAsset(document.AssetRequest{Asset: id, Path: path, Kind: asset.ArtAudio})
			if err != nil || d.Metadata == nil {
				t.Fatal("cannot open synthetic asset", err)
			}
			journal := d.Metadata.Code
			journal.ReplaceSnapshot([]byte("first unsaved text\n"), false)
			panelID := "asset.document/" + id.String()
			panel, ok := deps.Workspace.Panel(panelID)
			if !ok {
				t.Fatal("panel missing")
			}
			panel.(workspace.Closer).RequestClose()
			q := ed.TakeQuestions()
			if len(q) != 1 || q[0].Then == nil {
				t.Fatal("close decision missing")
			}
			journal.ReplaceSnapshot([]byte("newer unsaved text\n"), false)
			rev := journal.Rev()
			q[0].Then(choice)
			if ed.Docs.AssetDocument(id) != d || !deps.Workspace.Has(panelID) || d.Metadata.Code != journal ||
				journal.Rev() != rev || !journal.Dirty() || !journal.CanUndo() || string(journal.Bytes()) != "newer unsaved text\n" {
				t.Fatal("stale decision lost newer text, Undo or the panel")
			}
			if got, err := os.ReadFile(ed.Docs.Abs(path)); err != nil || !bytes.Equal(got, source) {
				t.Fatal("synthetic source changed", err)
			}
			if got, err := os.ReadFile(ed.Docs.Abs(path + ".meta")); err != nil || !bytes.Equal(got, metadata) {
				t.Fatal("synthetic metadata changed", err)
			}
		})
	}
}

// An older close decision cannot inherit a newer disk-baseline authorization.
func TestTextAssetCloseRejectsLaterDiskBaseline(t *testing.T) {
	for _, part := range []string{"source", "metadata"} {
		for _, choice := range []int{0, 1} {
			name := part + "/save"
			if choice == 1 {
				name = part + "/discard"
			}
			t.Run(name, func(t *testing.T) {
				r, deps := setup(t)
				ed, root := deps.Editor, t.TempDir()
				ed.Docs = document.NewManager(document.Options{Root: root})
				if err := r.Run("baseline-test", func(r *Registry) error {
					return r.DocumentHandler(document.Handler{ID: "baseline.test", Kinds: []asset.ArtifactKind{asset.ArtAudio},
						Capabilities: document.View | document.EditSource | document.EditMetadata, TextSource: true, Open: r.DocumentView(nil)})
				}); err != nil {
					t.Fatal(err)
				}
				const path = "assets/private.wav"
				for _, rel := range []string{path, path + ".meta"} {
					if err := document.WriteAtomic(ed.Docs.Abs(rel), []byte("saved\n")); err != nil {
						t.Fatal(err)
					}
				}
				id := ids.AssetID{Lo: 701}
				d, err := ed.Docs.OpenAsset(document.AssetRequest{Asset: id, Path: path, Kind: asset.ArtAudio})
				if err != nil || d.Source == nil || d.Metadata == nil {
					t.Fatal("cannot open synthetic asset", err)
				}
				script := d.Source
				if part == "metadata" {
					script = d.Metadata
				}
				journal := script.Code
				journal.ReplaceSnapshot([]byte("local work\n"), false)
				revision := journal.Rev()
				panelID := "asset.document/" + id.String()
				panel, ok := deps.Workspace.Panel(panelID)
				if !ok {
					t.Fatal("asset panel missing")
				}
				panel.(workspace.Closer).RequestClose()
				questions := ed.TakeQuestions()
				if len(questions) != 1 || questions[0].Then == nil {
					t.Fatal("asset close decision missing")
				}
				external := []byte("external later work\n")
				if err := os.WriteFile(ed.Docs.Abs(script.Path), external, 0o644); err != nil {
					t.Fatal(err)
				}
				ed.Docs.KeepScript(script)
				if count, err := ed.Docs.WriteRecovery(); err != nil || count != 1 {
					t.Fatal("cannot prepare owned recovery", count, err)
				}
				recovery := filepath.Join(root, filepath.FromSlash(document.RecoveryDir), hex.EncodeToString([]byte(script.Path))+document.ScriptExt)
				before, err := os.ReadFile(recovery)
				if err != nil {
					t.Fatal(err)
				}
				questions[0].Then(choice)
				if ed.Docs.AssetDocument(id) != d || !deps.Workspace.Has(panelID) || script.Code != journal ||
					journal.Rev() != revision || !journal.Dirty() || string(journal.Bytes()) != "local work\n" {
					t.Fatal("stale asset close lost the working document")
				}
				if notice, ok := ed.LastNotice(); !ok || notice.Level != context.LevelWarn {
					t.Fatal("stale asset close was not reported")
				}
				if got, err := os.ReadFile(recovery); err != nil || !bytes.Equal(got, before) {
					t.Fatal("stale asset close lost owned recovery", err)
				}
				if got, err := os.ReadFile(ed.Docs.Abs(script.Path)); err != nil || !bytes.Equal(got, external) {
					t.Fatal("stale asset close overwrote external source", err)
				}
			})
		}
	}
}

func TestTextAssetSaveCallbackPreservesNewerRedo(t *testing.T) {
	r, deps := setup(t)
	ed := deps.Editor
	ed.Docs = document.NewManager(document.Options{Root: t.TempDir()})
	if err := r.Run("save-test", func(r *Registry) error {
		return r.DocumentHandler(document.Handler{ID: "audio.test", Kinds: []asset.ArtifactKind{asset.ArtAudio},
			Capabilities: document.View | document.EditMetadata, Open: r.DocumentView(nil)})
	}); err != nil {
		t.Fatal(err)
	}
	const path = "assets/private.wav"
	if err := document.WriteAtomic(ed.Docs.Abs(path), []byte("synthetic audio")); err != nil {
		t.Fatal(err)
	}
	if err := document.WriteAtomic(ed.Docs.Abs(path+".meta"), []byte("saved metadata\n")); err != nil {
		t.Fatal(err)
	}
	id := ids.AssetID{Lo: 102}
	d, err := ed.Docs.OpenAsset(document.AssetRequest{Asset: id, Path: path, Kind: asset.ArtAudio})
	if err != nil || d.Metadata == nil {
		t.Fatal("cannot open asset", err)
	}
	code := d.Metadata.Code
	code.ReplaceSnapshot([]byte("user chose to save\n"), false)
	panelID := "asset.document/" + id.String()
	panel, ok := deps.Workspace.Panel(panelID)
	if !ok {
		t.Fatal("panel missing")
	}
	panel.(workspace.Closer).RequestClose()
	questions := ed.TakeQuestions()
	if len(questions) != 1 || questions[0].Then == nil {
		t.Fatal("close decision missing")
	}
	called := false
	off := ed.Docs.Subscribe(func(event document.Event) {
		if called || event.Kind != document.EvSourceSaved || event.Doc != d.Metadata.ID {
			return
		}
		called = true
		code.ReplaceSnapshot([]byte("newer edit\n"), false)
		if !code.Undo() || !code.CanRedo() || code.Dirty() {
			t.Fatal("cannot prepare clean callback Redo")
		}
	})
	defer off()
	questions[0].Then(0)
	if !called || ed.Docs.AssetDocument(id) != d || !deps.Workspace.Has(panelID) || !code.CanRedo() {
		t.Fatal("Save callback lost the newer Redo or panel")
	}
	if got, err := os.ReadFile(ed.Docs.Abs(path + ".meta")); err != nil || string(got) != "user chose to save\n" {
		t.Fatal("authorized Save did not persist", err)
	}
}
