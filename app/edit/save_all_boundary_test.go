package edit

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/document"
)

// The headless editor uses documents and recovery files from a temporary project.
func TestSaveAllCommandRejectsLaterScriptWork(t *testing.T) {
	p := newProject(t)
	s, err := Open(p, headless())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if !s.Step() {
		t.Fatal("cannot start the editor")
	}
	ed := s.App.Context()
	const first, second = "scripts/first.aes", "scripts/second.aes"
	for _, path := range []string{first, second} {
		if err := document.WriteAtomic(ed.Docs.Abs(path), []byte("before\n")); err != nil {
			t.Fatal(err)
		}
	}
	a, err := ed.Docs.OpenScript(first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ed.Docs.OpenScript(second)
	if err != nil {
		t.Fatal(err)
	}
	a.Code.ReplaceSnapshot([]byte("requested first\n"), false)
	b.Code.ReplaceSnapshot([]byte("requested second\n"), false)
	recovery := filepath.Join(p.Root, filepath.FromSlash(document.RecoveryDir), hex.EncodeToString([]byte(second))+document.ScriptExt)
	var savedRecovery []byte
	called := false
	off := ed.Docs.Subscribe(func(ev document.Event) {
		if called || ev.Kind != document.EvSourceSaved || ev.Doc != a.ID {
			return
		}
		called = true
		b.Code.ReplaceSnapshot([]byte("later work\n"), false)
		if _, err := ed.Docs.WriteRecovery(); err != nil {
			t.Fatal("cannot write synthetic recovery", err)
		}
		savedRecovery, err = os.ReadFile(recovery)
		if err != nil {
			t.Fatal(err)
		}
	})
	defer off()
	if err := ed.Commands.Run(command.FileSaveAll); err == nil || !called {
		t.Fatal("Save All command accepted later work", err)
	}
	if ed.Docs.Script(second) != b || !b.Dirty() || string(b.Code.Bytes()) != "later work\n" {
		t.Fatal("Save All command lost later work")
	}
	if got, err := os.ReadFile(recovery); err != nil || !bytes.Equal(got, savedRecovery) {
		t.Fatal("Save All command removed later recovery", err)
	}
	if got, err := os.ReadFile(ed.Docs.Abs(first)); err != nil || string(got) != "requested first\n" {
		t.Fatal("completed first write was not retained", err)
	}
	if got, err := os.ReadFile(ed.Docs.Abs(second)); err != nil || string(got) != "before\n" {
		t.Fatal("Save All command published later work", err)
	}
}

func TestSaveAllCommandRejectsLaterStructuredWork(t *testing.T) {
	for _, table := range []bool{false, true} {
		for _, view := range []bool{false, true} {
			t.Run(structuredCase(table, view, "workspace"), func(t *testing.T) {
				f := newStructuredSaveFixture(t, table, view)
				if err := f.set(2); err != nil || !f.dirty() {
					t.Fatal("cannot prepare structured work", err)
				}
				const path = "scripts/private.aes"
				if err := document.WriteAtomic(f.ed.Docs.Abs(path), []byte("before\n")); err != nil {
					t.Fatal(err)
				}
				text, err := f.ed.Docs.OpenScript(path)
				if err != nil {
					t.Fatal(err)
				}
				text.Code.ReplaceSnapshot([]byte("requested\n"), false)
				called := false
				var newer []byte
				off := f.ed.Docs.Subscribe(func(ev document.Event) {
					if called || ev.Kind != document.EvSourceSaved || ev.Doc != text.ID {
						return
					}
					called = true
					if err := f.set(3); err != nil {
						t.Fatal(err)
					}
					newer = bytes.Clone(f.working())
				})
				defer off()
				if err := f.ed.Commands.Run(command.FileSaveAll); err == nil || !called {
					t.Fatal("Save All command accepted later structured work", err)
				}
				if f.ed.Docs.AssetDocument(f.owner.Asset) != f.owner || !f.dirty() || !bytes.Equal(f.working(), newer) {
					t.Fatal("Save All command lost later structured work")
				}
				if got, err := os.ReadFile(f.abs); err != nil || !bytes.Equal(got, f.original) {
					t.Fatal("Save All command published later structured work", err)
				}
			})
		}
	}
}
