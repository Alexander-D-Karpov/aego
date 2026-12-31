package editor

import (
	"bytes"
	"os"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/audiosidecar"
	"go.akarpov.ru/aego/editor/core/document"
)

func TestSaveAudioEditsSharedJournal(t *testing.T) {
	for _, ext := range []string{".wav", ".ogg"} {
		t.Run(ext, func(t *testing.T) {
			f := newWorkingAudioFixture(t, ext, true)
			pl := f.ed.Pipeline
			raw, err := audiosidecar.Encode(f.meta, f.doc.Path, volatileWorkingCandidate(t, f))
			if err != nil {
				t.Fatal(err)
			}
			published, events := 0, 0
			docs := document.NewManager(document.Options{Root: f.ed.Project.Root, SourceWrite: pl.GuardSourceWrite, SaveMetadata: func(name string, before [32]byte, data []byte, current func() bool) (func(), error) {
				b, err := pl.SaveAudioMetadata(name, before, data, current)
				if err != nil || b == nil {
					return nil, err
				}
				return func() { published++; f.ed.ApplyBatch(b) }, nil
			}})
			docs.Subscribe(func(e document.Event) {
				if e.Kind == document.EvSourceSaved {
					if !e.Imported || published != events+1 {
						t.Fatal("publication order")
					}
					events++
				}
			})
			j, err := docs.OpenScript(f.doc.Path + asset.MetaSuffix)
			if err != nil {
				t.Fatal(err)
			}
			j.Code.ReplaceSnapshot(raw, false)
			for i := 0; i < 3; i++ {
				if i == 1 && !j.Code.Undo() || i == 2 && !j.Code.Redo() {
					t.Fatal("missing history")
				}
				if !j.Dirty() {
					t.Fatal("lost pending checkpoint")
				}
				if err := docs.SaveScript(j); err != nil {
					t.Fatal(err)
				}
				if j.Dirty() || events != i+1 {
					t.Fatal("wrong checkpoint")
				}
				m, ok := pl.MetaOf(f.id)
				if !ok || m.AudioEdit != (i != 1) {
					t.Fatal("wrong publication")
				}
				if disk, err := os.ReadFile(f.file); err != nil || !bytes.Equal(disk, f.source) {
					t.Fatal("overwrote original")
				}
			}
			if !j.Code.Undo() {
				t.Fatal("undo after save")
			}
			if err = os.WriteFile(f.file, append(bytes.Clone(f.source), 42), 0644); err != nil {
				t.Fatal(err)
			}
			if err = docs.SaveScript(j); err == nil || !j.Dirty() || events != 3 {
				t.Fatal("overwrote externally changed recording", err)
			}
			if disk, err := os.ReadFile(f.file + asset.MetaSuffix); err != nil || !bytes.Equal(disk, raw) {
				t.Fatal("overwrote metadata on conflict")
			}
		})
	}
}
