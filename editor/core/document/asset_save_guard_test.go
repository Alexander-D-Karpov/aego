package document

import (
	"bytes"
	"os"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
)

// Each callback and recovery belongs to a synthetic temporary project.
func TestAssetSaveDoesNotPublishLaterMetadata(t *testing.T) {
	for _, all := range []bool{false, true} {
		for _, dirty := range []bool{false, true} {
			label := "asset"
			if all {
				label = "all"
			}
			if dirty {
				label += "/metadata-dirty"
			} else {
				label += "/metadata-clean"
			}
			t.Run(label, func(t *testing.T) {
				m := newManager(t)
				if err := m.Handlers().Register(Handler{ID: "test.source-meta", Kinds: []asset.ArtifactKind{asset.ArtMaterial},
					Capabilities: View | EditSource | EditMetadata, TextSource: true}); err != nil {
					t.Fatal(err)
				}
				const path = "assets/private.aemat"
				metaBefore, requested := []byte("metadata before\n"), []byte("source requested\n")
				if err := WriteAtomic(m.Abs(path), []byte("source before\n")); err != nil {
					t.Fatal(err)
				}
				if err := WriteAtomic(m.Abs(path+".meta"), metaBefore); err != nil {
					t.Fatal(err)
				}
				d, err := m.OpenAsset(AssetRequest{Asset: ids.AssetID{Lo: 91}, Path: path, Kind: asset.ArtMaterial})
				if err != nil || d.Source == nil || d.Metadata == nil {
					t.Fatal("cannot open synthetic asset", err)
				}
				d.Source.Code.ReplaceSnapshot(requested, false)
				if dirty {
					d.Metadata.Code.ReplaceSnapshot([]byte("metadata requested\n"), false)
				}
				called := false
				var recovery []byte
				off := m.Subscribe(func(event Event) {
					if called || event.Kind != EvSourceSaved || event.Doc != d.Source.ID {
						return
					}
					called = true
					d.Metadata.Code.ReplaceSnapshot([]byte("newer metadata\n"), false)
					if count, err := m.writeScriptRecovery(); err != nil || count != 1 {
						t.Fatal("cannot write newer recovery", count, err)
					}
					var err error
					recovery, err = os.ReadFile(m.scriptRecoveryFile(path + ".meta"))
					if err != nil {
						t.Fatal(err)
					}
				})
				defer off()
				if all {
					err = m.SaveAll()
				} else {
					err = m.SaveAsset(d)
				}
				if err == nil || !called {
					t.Fatal("Save accepted newer metadata or callback did not run", err)
				}
				if !d.Metadata.Dirty() || string(d.Metadata.Code.Bytes()) != "newer metadata\n" {
					t.Fatal("Save acknowledged or lost newer metadata")
				}
				if got, err := os.ReadFile(m.Abs(path)); err != nil || !bytes.Equal(got, requested) {
					t.Fatal("authorized source postimage differs", err)
				}
				if got, err := os.ReadFile(m.Abs(path + ".meta")); err != nil || !bytes.Equal(got, metaBefore) {
					t.Fatal("Save unexpectedly published newer metadata", err)
				}
				if got, err := os.ReadFile(m.scriptRecoveryFile(path + ".meta")); err != nil || !bytes.Equal(got, recovery) {
					t.Fatal("Save discarded newer metadata recovery", err)
				}
			})
		}
	}
}

func TestAssetSaveRejectsLaterMetadataBaseline(t *testing.T) {
	for _, all := range []bool{false, true} {
		for _, stage := range []string{"before-save", "source-saved"} {
			name := "asset/" + stage
			if all {
				name = "all/" + stage
			}
			t.Run(name, func(t *testing.T) {
				m := newManager(t)
				if err := m.Handlers().Register(Handler{ID: "test.source-meta", Kinds: []asset.ArtifactKind{asset.ArtMaterial},
					Capabilities: View | EditSource | EditMetadata, TextSource: true}); err != nil {
					t.Fatal(err)
				}
				const path = "assets/private.aemat"
				for _, rel := range []string{path, path + ".meta"} {
					if err := WriteAtomic(m.Abs(rel), []byte("before\n")); err != nil {
						t.Fatal(err)
					}
				}
				d, err := m.OpenAsset(AssetRequest{Asset: ids.AssetID{Lo: 701}, Path: path, Kind: asset.ArtMaterial})
				if err != nil || d.Source == nil || d.Metadata == nil {
					t.Fatal("cannot open synthetic asset", err)
				}
				d.Source.Code.ReplaceSnapshot([]byte("requested source\n"), false)
				d.Metadata.Code.ReplaceSnapshot([]byte("requested metadata\n"), false)
				external := []byte("external metadata\n")
				var recovery []byte
				called := false
				change := func() {
					if called {
						t.Fatal("baseline callback repeated")
					}
					called = true
					if err := os.WriteFile(m.Abs(path+".meta"), external, 0o644); err != nil {
						t.Fatal(err)
					}
					m.KeepScript(d.Metadata)
					if count, err := m.writeScriptRecovery(); err != nil || count < 1 {
						t.Fatal("cannot prepare owned recovery", count, err)
					}
					recovery, err = os.ReadFile(m.scriptRecoveryFile(path + ".meta"))
					if err != nil {
						t.Fatal(err)
					}
				}
				if stage == "before-save" {
					d.Binding.BeforeSave = func() error { change(); return nil }
				} else {
					off := m.Subscribe(func(event Event) {
						if !called && event.Kind == EvSourceSaved && event.Doc == d.Source.ID {
							change()
						}
					})
					defer off()
				}
				if all {
					err = m.SaveAll()
				} else {
					err = m.SaveAsset(d)
				}
				if err == nil || !called || !d.Metadata.Dirty() || string(d.Metadata.Code.Bytes()) != "requested metadata\n" {
					t.Fatal("Save accepted a later metadata baseline", err)
				}
				if got, err := os.ReadFile(m.Abs(path + ".meta")); err != nil || !bytes.Equal(got, external) {
					t.Fatal("Save overwrote the later external metadata", err)
				}
				if got, err := os.ReadFile(m.scriptRecoveryFile(path + ".meta")); err != nil || !bytes.Equal(got, recovery) {
					t.Fatal("Save removed later owned recovery", err)
				}
				wantSource := "before\n"
				if stage == "source-saved" {
					wantSource = "requested source\n"
				}
				if got, err := os.ReadFile(m.Abs(path)); err != nil || string(got) != wantSource {
					t.Fatal("authorized source write differs", err)
				}
			})
		}
	}
}

func TestSaveAllAllowsCurrentTextCheckpoints(t *testing.T) {
	m := newManager(t)
	for _, path := range []string{"scripts/first.aes", "scripts/second.aes"} {
		if err := WriteAtomic(m.Abs(path), []byte("before\n")); err != nil {
			t.Fatal(err)
		}
		d, err := m.OpenScript(path)
		if err != nil {
			t.Fatal(err)
		}
		d.Code.ReplaceSnapshot([]byte("requested\n"), false)
	}
	if err := m.SaveAll(); err != nil {
		t.Fatal("current Save All failed", err)
	}
	for _, d := range m.Scripts() {
		if d.Dirty() || !d.Code.Undo() || !d.Dirty() {
			t.Fatal("Save All lost a checkpoint or Undo", d.Path)
		}
		if got, err := os.ReadFile(m.Abs(d.Path)); err != nil || string(got) != "requested\n" {
			t.Fatal("current Save All wrote the wrong data", err)
		}
	}
}

func TestSaveAllRejectsLaterChangesToAnotherScript(t *testing.T) {
	m := newManager(t)
	const first, second = "scripts/first.aes", "scripts/second.aes"
	for _, path := range []string{first, second} {
		if err := WriteAtomic(m.Abs(path), []byte("before\n")); err != nil {
			t.Fatal(err)
		}
	}
	a, err := m.OpenScript(first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.OpenScript(second)
	if err != nil {
		t.Fatal(err)
	}
	a.Code.ReplaceSnapshot([]byte("first requested\n"), false)
	b.Code.ReplaceSnapshot([]byte("second requested\n"), false)
	called := false
	off := m.Subscribe(func(event Event) {
		if !called && event.Kind == EvSourceSaved && event.Doc == a.ID {
			called = true
			b.Code.ReplaceSnapshot([]byte("later work\n"), false)
		}
	})
	defer off()
	if err := m.SaveAll(); err == nil || !called || !b.Dirty() || string(b.Code.Bytes()) != "later work\n" {
		t.Fatal("Save All accepted or lost a later edit", err)
	}
	if got, err := os.ReadFile(m.Abs(first)); err != nil || string(got) != "first requested\n" {
		t.Fatal("authorized first save differs", err)
	}
	if got, err := os.ReadFile(m.Abs(second)); err != nil || string(got) != "before\n" {
		t.Fatal("Save All published a later edit to another script", err)
	}
}

func TestAssetSaveSceneStages(t *testing.T) {
	for _, later := range []bool{false, true} {
		name := "current-scene"
		if later {
			name = "later-scene"
		}
		t.Run(name, func(t *testing.T) {
			m := newManager(t)
			if err := m.Handlers().Register(Handler{ID: "test.scene-source", Kinds: []asset.ArtifactKind{asset.ArtMaterial},
				Capabilities: View | EditSource, TextSource: true}); err != nil {
				t.Fatal(err)
			}
			const path = "assets/private.aemat"
			if err := WriteAtomic(m.Abs(path), []byte("before\n")); err != nil {
				t.Fatal(err)
			}
			d, err := m.OpenAsset(AssetRequest{Asset: ids.AssetID{Lo: 92}, Path: path, Kind: asset.ArtMaterial})
			if err != nil || d.Source == nil {
				t.Fatal("cannot open source", err)
			}
			sc := m.New("scenes/private.aescene", sampleScene(m, 1))
			if err := m.Save(sc.ID); err != nil {
				t.Fatal(err)
			}
			d.Scene = sc
			if later {
				d.Source.Code.ReplaceSnapshot([]byte("requested\n"), false)
				called := false
				off := m.Subscribe(func(event Event) {
					if !called && event.Kind == EvSourceSaved && event.Doc == d.Source.ID {
						called = true
						sc.MarkDirty()
					}
				})
				defer off()
				if err := m.SaveAsset(d); err == nil || !called || !sc.Dirty() {
					t.Fatal("Save accepted later Scene work", err)
				}
			} else {
				sc.MarkDirty()
				if err := m.SaveAsset(d); err != nil || sc.Dirty() {
					t.Fatal("current Scene Save did not complete", err)
				}
			}
		})
	}
}
