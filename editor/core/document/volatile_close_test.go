package document

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
)

func prepareVolatileCloseState(t *testing.T, d *ScriptDocument, branch string) {
	t.Helper()
	if branch == "dirty" {
		addVolatileEdit(t, d)
	} else {
		prepareHiddenVolatileHistory(t, d, branch)
	}
}

func TestCloseScriptRetainsVolatileHistory(t *testing.T) {
	for _, branch := range []string{"dirty", "undo", "redo"} {
		t.Run(branch, func(t *testing.T) {
			m := newManager(t)
			const name = "assets/audio.meta"
			if err := WriteAtomic(m.Abs(name), []byte("saved metadata\n")); err != nil {
				t.Fatal(err)
			}
			d, err := m.OpenScript(name)
			if err != nil {
				t.Fatal(err)
			}
			// Clean text must not erase an older owned recovery or structured history.
			d.Code.ReplaceSnapshot([]byte("earlier unsaved text\n"), false)
			if count, err := m.writeScriptRecovery(); err != nil || count != 1 {
				t.Fatal("cannot prepare prior recovery", count, err)
			}
			recovery := m.scriptRecoveryFile(name)
			previous, err := os.ReadFile(recovery)
			if err != nil || !d.Code.Undo() || d.Dirty() {
				t.Fatal("cannot return to the saved text", err)
			}
			prepareVolatileCloseState(t, d, branch)
			journal, rev := d.Code, d.Code.Rev()
			text, value := bytes.Clone(journal.Bytes()), []byte(nil)
			value, _ = journal.Volatile()
			undo, redo := journal.CanUndo(), journal.CanRedo()
			m.CloseScript(d)
			again, err := m.OpenScript(name)
			if err != nil || again != d || d.Code != journal || journal.Rev() != rev ||
				journal.CanUndo() != undo || journal.CanRedo() != redo || !bytes.Equal(journal.Bytes(), text) {
				t.Fatal("normal close lost the shared journal or a history branch", err)
			}
			current, _ := journal.Volatile()
			if !bytes.Equal(current, value) {
				t.Fatal("normal close changed the structured state")
			}
			if got, err := os.ReadFile(recovery); err != nil || !bytes.Equal(got, previous) {
				t.Fatal("normal close changed prior recovery", err)
			}
			if got, err := os.ReadFile(m.Abs(name)); err != nil || string(got) != "saved metadata\n" {
				t.Fatal("normal close changed the source", err)
			}
			if err := m.DiscardScript(d); err != nil {
				t.Fatal("explicit discard failed", err)
			}
			m.CloseScript(d)
			if m.Script(name) != nil {
				t.Fatal("explicitly discarded script remained open")
			}
		})
	}
}

func volatileSourceAsset(t *testing.T) (*Manager, *AssetDocument) {
	t.Helper()
	m := newManager(t)
	if err := m.Handlers().Register(Handler{ID: "test.source", Kinds: []asset.ArtifactKind{asset.ArtMaterial},
		Capabilities: View | EditSource, TextSource: true}); err != nil {
		t.Fatal(err)
	}
	const name = "assets/example.aemat"
	if err := WriteAtomic(m.Abs(name), []byte("saved source\n")); err != nil {
		t.Fatal(err)
	}
	d, err := m.OpenAsset(AssetRequest{Asset: ids.AssetID{Lo: 77}, Kind: asset.ArtMaterial, Path: name})
	if err != nil || d.Source == nil {
		t.Fatal("cannot open source asset", err)
	}
	return m, d
}

func TestCloseAssetRetainsVolatileHistoryUntilExplicitDiscard(t *testing.T) {
	for _, owner := range []string{"source", "metadata"} {
		for _, branch := range []string{"dirty", "undo", "redo"} {
			t.Run(owner+"/"+branch, func(t *testing.T) {
				var m *Manager
				var d *AssetDocument
				if owner == "source" {
					m, d = volatileSourceAsset(t)
				} else {
					m, d, _ = imageDocument(t)
				}
				text := d.Source
				if owner == "metadata" {
					text = d.Metadata
				}
				disk, err := os.ReadFile(m.Abs(text.Path))
				if err != nil {
					t.Fatal(err)
				}
				recovery := m.scriptRecoveryFile(text.Path)
				if err := os.MkdirAll(filepath.Dir(recovery), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(recovery, []byte("unowned recovery"), 0o600); err != nil {
					t.Fatal(err)
				}
				prepareVolatileCloseState(t, text, branch)
				journal, rev := text.Code, text.Code.Rev()
				closed, replaced := 0, 0
				d.Binding.Close = func() { closed++ }
				unsubscribe := m.Subscribe(func(e Event) {
					if e.Kind == EvScriptReplaced && e.Doc == text.ID {
						replaced++
					}
				})
				defer unsubscribe()
				release := text.RetainView()
				if err := m.CloseAsset(d.Asset, false); err == nil {
					t.Fatal("normal close accepted structured history")
				}
				if m.AssetDocument(d.Asset) != d || text.Code != journal || journal.Rev() != rev ||
					!journal.HasVolatileHistory() || closed != 0 || replaced != 0 {
					t.Fatal("refused close changed the asset, journal, or view")
				}
				if err := m.CloseAsset(d.Asset, true); err != nil {
					t.Fatal("explicit discard could not close the asset", err)
				}
				if m.AssetDocument(d.Asset) != nil || m.Script(text.Path) != text || text.Code == journal ||
					text.Code.HasVolatileHistory() || !bytes.Equal(text.Code.Bytes(), disk) || closed != 1 || replaced != 1 {
					t.Fatal("explicit discard did not reset the shared Code view")
				}
				if got, err := os.ReadFile(m.Abs(text.Path)); err != nil || !bytes.Equal(got, disk) {
					t.Fatal("asset close changed the source", err)
				}
				if got, err := os.ReadFile(recovery); err != nil || string(got) != "unowned recovery" {
					t.Fatal("asset close changed unowned recovery", err)
				}
				release()
				m.CloseScript(text)
				if m.Script(text.Path) != nil {
					t.Fatal("discarded script remained after its last view closed")
				}
			})
		}
	}
}

func TestCloseAssetRejectsVolatileHistoryIntroducedByCallbacks(t *testing.T) {
	for _, callback := range []string{"dirty", "close", "discard"} {
		t.Run(callback, func(t *testing.T) {
			m, d, _ := imageDocument(t)
			text := d.Metadata
			calls := 0
			introduce := func() {
				calls++
				prepareHiddenVolatileHistory(t, text, "redo")
			}
			switch callback {
			case "dirty":
				d.Binding.Dirty = func() bool { introduce(); return false }
			case "close":
				d.Binding.Close = introduce
			case "discard":
				prepareHiddenVolatileHistory(t, text, "undo")
				d.Binding.Discard = introduce
			}
			if err := m.CloseAsset(d.Asset, callback == "discard"); err == nil {
				t.Fatal("close accepted structured history introduced by a callback")
			}
			if calls != 1 || m.AssetDocument(d.Asset) != d || !text.Code.HasVolatileHistory() || !text.Code.CanRedo() {
				t.Fatal("refused close lost the late history or the document")
			}
		})
	}
}

func TestForcedClosePreservesLateOtherJournal(t *testing.T) {
	m := newManager(t)
	if err := m.Handlers().Register(Handler{ID: "test.source-and-metadata", Kinds: []asset.ArtifactKind{asset.ArtMaterial},
		Capabilities: View | EditSource | EditMetadata, TextSource: true}); err != nil {
		t.Fatal(err)
	}
	const name = "assets/shared.aemat"
	if err := WriteAtomic(m.Abs(name), []byte("saved source\n")); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(m.Abs(name+".meta"), []byte("saved metadata\n")); err != nil {
		t.Fatal(err)
	}
	d, err := m.OpenAsset(AssetRequest{Asset: ids.AssetID{Lo: 78}, Kind: asset.ArtMaterial, Path: name})
	if err != nil || d.Source == nil || d.Metadata == nil {
		t.Fatal("cannot open both shared journals", err)
	}
	prepareHiddenVolatileHistory(t, d.Source, "undo")
	metadata := d.Metadata.Code
	called := 0
	unsubscribe := m.Subscribe(func(e Event) {
		if e.Kind == EvScriptReplaced && e.Doc == d.Source.ID {
			called++
			prepareHiddenVolatileHistory(t, d.Metadata, "redo")
		}
	})
	defer unsubscribe()
	if err := m.CloseAsset(d.Asset, true); err == nil {
		t.Fatal("discard silently accepted history created in another journal by a replacement callback")
	}
	if called != 1 || m.AssetDocument(d.Asset) != d || d.Metadata.Code != metadata ||
		!metadata.HasVolatileHistory() || !metadata.CanRedo() {
		t.Fatal("late metadata history was discarded")
	}
	if d.Source.Code.HasVolatileHistory() {
		t.Fatal("the explicitly requested earlier source discard was unexpectedly rolled back")
	}
}

func TestForcedCloseChecksDirtyCallbackBeforeDiscard(t *testing.T) {
	m, d, _ := imageDocument(t)
	journal := d.Metadata.Code
	d.Binding.Dirty = func() bool {
		prepareHiddenVolatileHistory(t, d.Metadata, "redo")
		return false
	}
	if err := m.CloseAsset(d.Asset, true); err == nil {
		t.Fatal("forced close accepted history introduced by the dirty callback")
	}
	if m.AssetDocument(d.Asset) != d || d.Metadata.Code != journal || !journal.CanRedo() {
		t.Fatal("forced close discarded history created after its preflight")
	}
}

func TestForcedCloseChecksPendingCallbackBeforeClearingRecovery(t *testing.T) {
	m, d, _ := imageDocument(t)
	name := m.assetRecoveryPath(d)
	if err := m.writeRecoveryFile(name, []byte("owned prior recovery")); err != nil {
		t.Fatal(err)
	}
	d.Binding.Recovery = func() ([]byte, error) { return []byte("unused"), nil }
	d.Binding.PendingRecovery = func() bool {
		prepareHiddenVolatileHistory(t, d.Metadata, "redo")
		return false
	}
	if err := m.CloseAsset(d.Asset, true); err == nil {
		t.Fatal("close accepted history introduced by the pending recovery callback")
	}
	if m.AssetDocument(d.Asset) != d || !d.Metadata.Code.CanRedo() {
		t.Fatal("refused close lost the late structured history")
	}
	if got, err := os.ReadFile(name); err != nil || string(got) != "owned prior recovery" {
		t.Fatal("late structured work did not preserve earlier owned recovery", err)
	}
}

func TestCloseAssetDoesNotBlockUnrelatedVolatileHistory(t *testing.T) {
	m, d, _ := imageDocument(t)
	const otherPath = "assets/other.meta"
	if err := WriteAtomic(m.Abs(otherPath), []byte("saved\n")); err != nil {
		t.Fatal(err)
	}
	other, err := m.OpenScript(otherPath)
	if err != nil {
		t.Fatal(err)
	}
	prepareHiddenVolatileHistory(t, other, "redo")
	if err := m.CloseAsset(d.Asset, false); err != nil {
		t.Fatal("unrelated structured history blocked asset close", err)
	}
	if m.AssetDocument(d.Asset) != nil || m.Script(otherPath) != other || !other.Code.CanRedo() {
		t.Fatal("closing an unrelated asset lost the other journal")
	}
}
