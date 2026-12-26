package context

import (
	"os"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
)

func textCloseGuardFixture(t *testing.T) (*Editor, *document.AssetDocument) {
	t.Helper()
	m := document.NewManager(document.Options{Root: t.TempDir()})
	if err := m.Handlers().Register(document.Handler{ID: "test.audio", Kinds: []asset.ArtifactKind{asset.ArtAudio},
		Capabilities: document.View | document.EditMetadata}); err != nil {
		t.Fatal(err)
	}
	const path = "assets/private.wav"
	if err := document.WriteAtomic(m.Abs(path), []byte("synthetic audio")); err != nil {
		t.Fatal(err)
	}
	if err := document.WriteAtomic(m.Abs(path+".meta"), []byte("saved metadata\n")); err != nil {
		t.Fatal(err)
	}
	d, err := m.OpenAsset(document.AssetRequest{Asset: ids.AssetID{Lo: 41}, Path: path, Kind: asset.ArtAudio})
	if err != nil || d.Metadata == nil {
		t.Fatal("cannot open synthetic asset", err)
	}
	d.Metadata.Code.ReplaceSnapshot([]byte("dirty metadata\n"), false)
	return &Editor{Docs: m}, d
}

func TestGuardTextAssetCloseDetectsChanges(t *testing.T) {
	for _, change := range []string{"text", "undo", "saved", "conflict", "saved-count", "disk-baseline", "owner", "manager", "reopen"} {
		t.Run(change, func(t *testing.T) {
			ed, d := textCloseGuardFixture(t)
			unchanged := ed.GuardTextAssetClose(d)
			if unchanged == nil || !unchanged() {
				t.Fatal("current text asset was not guardable")
			}
			switch change {
			case "text":
				d.Metadata.Code.ReplaceSnapshot([]byte("newer metadata\n"), false)
			case "undo":
				if !d.Metadata.Code.Undo() {
					t.Fatal("cannot undo fixture edit")
				}
			case "saved":
				d.Metadata.Code.MarkSaved()
			case "conflict":
				d.Metadata.Conflict = true
			case "saved-count":
				d.Metadata.SavedEdits++
			case "disk-baseline":
				if err := os.WriteFile(ed.Docs.Abs(d.Metadata.Path), []byte("external metadata\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				ed.Docs.KeepScript(d.Metadata)
			case "owner":
				d.Binding.CanUndo = func() bool { return true }
			case "manager":
				ed.Docs = document.NewManager(document.Options{Root: t.TempDir()})
			case "reopen":
				manager, id, path := ed.Docs, d.Asset, d.Path
				if err := manager.CloseAsset(id, true); err != nil {
					t.Fatal(err)
				}
				if next, err := manager.OpenAsset(document.AssetRequest{Asset: id, Path: path, Kind: asset.ArtAudio}); err != nil || next == d {
					t.Fatal("cannot reopen synthetic asset", err)
				}
			}
			if unchanged() {
				t.Fatal("guard accepted changed state")
			}
		})
	}
}

func TestAssetHistoryCloseDecisionIsSingleAndGuarded(t *testing.T) {
	for _, stale := range []bool{false, true} {
		name := "current"
		if stale {
			name = "stale"
		}
		t.Run(name, func(t *testing.T) {
			ed, d := textCloseGuardFixture(t)
			code := d.Metadata.Code
			if err := code.AttachVolatile(); err != nil {
				t.Fatal(err)
			}
			if changed, err := code.ReplaceVolatile(code.Rev(), []byte("private state")); err != nil || !changed {
				t.Fatal("cannot prepare structured state", err)
			}
			unchanged := ed.GuardTextAssetClose(d)
			calls, discard := 0, false
			ed.AskDiscardAssetHistory(d, unchanged, func(ok bool) { calls++; discard = ok })
			questions := ed.TakeQuestions()
			if len(questions) != 1 || !questions[0].SafeChoice || questions[0].Then == nil {
				t.Fatal("safe decision missing")
			}
			if stale {
				if changed, err := code.ReplaceVolatile(code.Rev(), []byte("newer state")); err != nil || !changed {
					t.Fatal("cannot prepare later state", err)
				}
			}
			questions[0].Then(0)
			questions[0].Then(0)
			if calls != 1 || discard == stale || !code.HasVolatileHistory() {
				t.Fatal("duplicate or stale decision was accepted", calls, discard)
			}
		})
	}
}

func TestGuardAssetTextRevisionsAllowsSaveButRejectsNewEdits(t *testing.T) {
	ed, d := textCloseGuardFixture(t)
	unchanged := ed.GuardAssetTextRevisions(d)
	if unchanged == nil || !unchanged() {
		t.Fatal("current journal was not guardable")
	}
	d.Metadata.Code.MarkSaved()
	d.Metadata.SavedEdits++
	if !unchanged() {
		t.Fatal("acknowledging the saved baseline changed the edit revision")
	}
	if !d.Metadata.Code.Undo() || unchanged() {
		t.Fatal("guard accepted a newer Undo")
	}
}
