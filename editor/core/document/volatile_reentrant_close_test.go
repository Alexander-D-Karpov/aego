package document

import (
	"bytes"
	"os"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
)

// An older close must preserve a document reopened with the same AssetID and its recovery.
func TestCloseAssetPreservesReopenedDocumentDuringCallback(t *testing.T) {
	for _, callback := range []string{"replacement", "dirty", "pending-recovery", "discard", "close"} {
		t.Run(callback, func(t *testing.T) {
			m, original := volatileSourceAsset(t)
			source := original.Source
			req := AssetRequest{Asset: original.Asset, Path: original.Path, Kind: asset.ArtMaterial}
			if callback == "replacement" {
				prepareVolatileCloseState(t, source, "redo")
			}
			var reopened *AssetDocument
			called := false
			newRecovery := []byte("newly owned recovery")
			reopen := func() {
				if called {
					return
				}
				called = true
				if err := m.CloseAsset(req.Asset, false); err != nil {
					t.Fatal("cannot close the original during its callback", err)
				}
				var err error
				reopened, err = m.OpenAsset(req)
				if err != nil || reopened == original || reopened.Source == nil || reopened.Source == source {
					t.Fatal("cannot open a new document with the original asset ID", err)
				}
				if err := m.writeRecoveryFile(m.scriptRecoveryFile(reopened.Source.Path), newRecovery); err != nil {
					t.Fatal("cannot prepare new owned recovery", err)
				}
				prepareVolatileCloseState(t, reopened.Source, "redo")
			}
			switch callback {
			case "replacement":
				unsub := m.Subscribe(func(e Event) {
					if e.Kind == EvScriptReplaced && e.Doc == source.ID {
						reopen()
					}
				})
				defer unsub()
			case "dirty":
				original.Binding.Dirty = func() bool { reopen(); return false }
			case "pending-recovery":
				original.Binding.Recovery = func() ([]byte, error) { return nil, nil }
				original.Binding.PendingRecovery = func() bool { reopen(); return false }
			case "discard":
				original.Binding.Discard = reopen
			case "close":
				original.Binding.Close = reopen
			}
			err := m.CloseAsset(req.Asset, callback != "dirty" && callback != "close")
			if !called || reopened == nil {
				t.Fatal("fixture callback was not reached")
			}
			if err == nil {
				t.Error("old close did not reject a changed asset identity")
			}
			if m.AssetDocument(req.Asset) != reopened || m.Script(reopened.Source.Path) != reopened.Source ||
				!reopened.Source.Code.HasVolatileHistory() || !reopened.Source.Code.CanRedo() {
				t.Error("old close removed the new asset or its in-memory history")
			}
			if got, readErr := os.ReadFile(m.scriptRecoveryFile(reopened.Source.Path)); readErr != nil || !bytes.Equal(got, newRecovery) {
				t.Error("old close changed the new document's owned recovery", readErr)
			}
		})
	}
}

// A stale clean result must not discard an edit made by an owner callback.
func TestCloseAssetRetainsTextIntroducedByCallback(t *testing.T) {
	for _, callback := range []string{"dirty", "close"} {
		t.Run(callback, func(t *testing.T) {
			m, d := volatileSourceAsset(t)
			journal := d.Source.Code
			const newer = "newer unsaved source\n"
			edit := func() { journal.ReplaceSnapshot([]byte(newer), false) }
			if callback == "dirty" {
				d.Binding.Dirty = func() bool { edit(); return false }
			} else {
				d.Binding.Close = edit
			}
			if err := m.CloseAsset(d.Asset, false); err == nil {
				t.Error("normal close accepted text introduced by a callback")
			}
			if m.AssetDocument(d.Asset) != d || d.Source.Code != journal || !journal.Dirty() || string(journal.Bytes()) != newer {
				t.Error("normal close lost text introduced by a callback")
			}
		})
	}
}

// Removing an earlier asset must not make a close reuse its stale index.
func TestCloseAssetRejectsChangedAssetListDuringCallback(t *testing.T) {
	m, sibling, _ := imageDocument(t)
	if err := m.Handlers().Register(Handler{ID: "test.source", Kinds: []asset.ArtifactKind{asset.ArtMaterial},
		Capabilities: View | EditSource, TextSource: true}); err != nil {
		t.Fatal(err)
	}
	const path = "assets/second.aemat"
	if err := WriteAtomic(m.Abs(path), []byte("saved source\n")); err != nil {
		t.Fatal(err)
	}
	target, err := m.OpenAsset(AssetRequest{Asset: ids.AssetID{Lo: 77}, Path: path, Kind: asset.ArtMaterial})
	if err != nil || target.Source == nil {
		t.Fatal("cannot open target", err)
	}
	prepareVolatileCloseState(t, target.Source, "redo")
	called := false
	unsub := m.Subscribe(func(e Event) {
		if !called && e.Kind == EvScriptReplaced && e.Doc == target.Source.ID {
			called = true
			if closeErr := m.CloseAsset(sibling.Asset, false); closeErr != nil {
				t.Fatal("cannot close sibling during callback", closeErr)
			}
		}
	})
	defer unsub()
	var panicValue any
	func() {
		defer func() { panicValue = recover() }()
		err = m.CloseAsset(target.Asset, true)
	}()
	if panicValue != nil {
		t.Errorf("close used a stale asset index: %v", panicValue)
	}
	if !called || err == nil || m.AssetDocument(target.Asset) != target || m.AssetDocument(sibling.Asset) != nil {
		t.Fatal("changed asset list did not preserve the target", called, err)
	}
}

// Closing an outdated Code view must not remove the replacement's recovery.
func TestCloseScriptIgnoresStaleDocumentRecovery(t *testing.T) {
	m := newManager(t)
	const path = "assets/audio.meta"
	if err := WriteAtomic(m.Abs(path), []byte("saved metadata\n")); err != nil {
		t.Fatal(err)
	}
	old, err := m.OpenScript(path)
	if err != nil {
		t.Fatal(err)
	}
	m.CloseScript(old)
	current, err := m.OpenScript(path)
	if err != nil || current == old {
		t.Fatal("cannot open a new journal", err)
	}
	current.Code.ReplaceSnapshot([]byte("new unsaved text\n"), false)
	if count, err := m.writeScriptRecovery(); err != nil || count != 1 {
		t.Fatal("cannot prepare current owned recovery", count, err)
	}
	recovery := m.scriptRecoveryFile(path)
	before, err := os.ReadFile(recovery)
	if err != nil {
		t.Fatal(err)
	}
	m.CloseScript(old)
	if m.Script(path) != current || !current.Dirty() {
		t.Error("stale close changed the current journal")
	}
	if got, err := os.ReadFile(recovery); err != nil || !bytes.Equal(got, before) {
		t.Error("stale close changed the current owned recovery", err)
	}
}
