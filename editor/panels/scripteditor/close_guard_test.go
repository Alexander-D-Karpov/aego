package scripteditor

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	edws "go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/script/workspace"
)

// These projects, documents and owned recovery files are temporary fixtures.
func codeCloseFixture(t *testing.T) (*Host, *context.Editor, *document.ScriptDocument, *Panel, string) {
	t.Helper()
	root := t.TempDir()
	ws, err := workspace.Open(workspace.Config{Root: root, Module: "game"})
	if err != nil {
		t.Fatal(err)
	}
	docs := document.NewManager(document.Options{Root: root})
	const path = "scripts/private.aes"
	if err := document.WriteAtomic(docs.Abs(path), []byte("saved text\n")); err != nil {
		t.Fatal(err)
	}
	doc, err := docs.OpenScript(path)
	if err != nil {
		t.Fatal(err)
	}
	ed := &context.Editor{Docs: docs, Commands: command.New()}
	h := NewHost(langsvc.New(ws, nil))
	h.Attach(Deps{Docs: ed, Notices: ed, Commands: ed.Commands}, edws.New(root, nil))
	t.Cleanup(h.offDocs)
	return h, ed, doc, h.show(doc), root
}

func drainCodeClose(t *testing.T, h *Host) {
	t.Helper()
	for steps := 0; len(h.queue) != 0; steps++ {
		if steps == 20 {
			t.Fatal("Code close queue did not settle")
		}
		q := h.queue
		h.queue = nil
		for _, f := range q {
			f()
		}
	}
}

func codeCloseRecovery(t *testing.T, ed *context.Editor, root, path string) (string, []byte) {
	t.Helper()
	if count, err := ed.Docs.WriteRecovery(); err != nil || count != 1 {
		t.Fatal("cannot prepare owned recovery", count, err)
	}
	recovery := filepath.Join(root, filepath.FromSlash(document.RecoveryDir), hex.EncodeToString([]byte(path))+document.ScriptExt)
	raw, err := os.ReadFile(recovery)
	if err != nil {
		t.Fatal(err)
	}
	return recovery, raw
}

func TestCodeCloseRejectsStaleDecision(t *testing.T) {
	for _, action := range []string{"save", "discard"} {
		for _, change := range []string{"edit", "undo", "replacement"} {
			t.Run(action+"/"+change, func(t *testing.T) {
				h, ed, doc, panel, root := codeCloseFixture(t)
				doc.Code.ReplaceSnapshot([]byte("first edit\n"), false)
				h.requestClose(panel)
				drainCodeClose(t, h)
				questions := ed.TakeQuestions()
				if len(questions) != 1 || questions[0].Then == nil {
					t.Fatal("missing initial close prompt")
				}
				if change == "replacement" {
					if err := ed.Docs.DiscardScript(doc); err != nil {
						t.Fatal(err)
					}
				}
				doc.Code.ReplaceSnapshot([]byte("newer edit\n"), false)
				if change == "undo" && !doc.Code.Undo() {
					t.Fatal("cannot create hidden Redo")
				}
				journal, revision, newer := doc.Code, doc.Code.Rev(), bytes.Clone(doc.Code.Bytes())
				recovery, saved := codeCloseRecovery(t, ed, root, doc.Path)
				choice := 0
				if action == "discard" {
					choice = 1
				}
				questions[0].Then(choice)
				questions[0].Then(1 - choice)
				drainCodeClose(t, h)
				if ed.Docs.Script(doc.Path) != doc || h.panels[doc.Path] != panel || doc.Code != journal ||
					doc.Code.Rev() != revision || !bytes.Equal(doc.Code.Bytes(), newer) || change == "undo" && !doc.Code.CanRedo() {
					t.Fatal("stale Code close decision lost or detached newer work")
				}
				if notice, ok := ed.LastNotice(); !ok || notice.Level != context.LevelWarn {
					t.Fatal("stale Code close decision was not reported")
				}
				if raw, err := os.ReadFile(recovery); err != nil || !bytes.Equal(raw, saved) {
					t.Fatal("stale Code close decision changed newer recovery", err)
				}
				if raw, err := os.ReadFile(ed.Docs.Abs(doc.Path)); err != nil || string(raw) != "saved text\n" {
					t.Fatal("stale Code close decision saved a later edit", err)
				}
			})
		}
	}
}

func TestCodeClosePreservesWorkAfterDecision(t *testing.T) {
	for _, when := range []string{"saved-callback", "discard-callback", "queued-close"} {
		t.Run(when, func(t *testing.T) {
			h, ed, doc, panel, root := codeCloseFixture(t)
			doc.Code.ReplaceSnapshot([]byte("first edit\n"), false)
			h.requestClose(panel)
			drainCodeClose(t, h)
			questions := ed.TakeQuestions()
			if len(questions) != 1 || questions[0].Then == nil {
				t.Fatal("missing close prompt")
			}
			var recovery string
			var recoveryBytes []byte
			called := false
			edit := func() {
				if called {
					t.Fatal("callback was repeated")
				}
				called = true
				doc.Code.ReplaceSnapshot([]byte("newer edit\n"), false)
				recovery, recoveryBytes = codeCloseRecovery(t, ed, root, doc.Path)
			}
			off := ed.Docs.Subscribe(func(event document.Event) {
				if when == "saved-callback" && event.Kind == document.EvSourceSaved || when == "discard-callback" && event.Kind == document.EvScriptReplaced {
					edit()
				}
			})
			defer off()
			choice := 0
			if when == "discard-callback" {
				choice = 1
			}
			questions[0].Then(choice)
			if when == "queued-close" {
				edit()
			}
			drainCodeClose(t, h)
			if !called || ed.Docs.Script(doc.Path) != doc || h.panels[doc.Path] != panel || !doc.Dirty() || string(doc.Code.Bytes()) != "newer edit\n" {
				t.Fatal("Code close lost work added after the decision")
			}
			if raw, err := os.ReadFile(recovery); err != nil || !bytes.Equal(raw, recoveryBytes) {
				t.Fatal("Code close removed newer owned recovery", err)
			}
		})
	}
}

// A stale close decision must not inherit a later disk-baseline acknowledgement.
func TestCodeCloseRejectsChangedDiskBaseline(t *testing.T) {
	for _, action := range []string{"save", "discard"} {
		t.Run(action, func(t *testing.T) {
			h, ed, doc, panel, root := codeCloseFixture(t)
			doc.Code.ReplaceSnapshot([]byte("local work\n"), false)
			h.requestClose(panel)
			drainCodeClose(t, h)
			questions := ed.TakeQuestions()
			if len(questions) != 1 || questions[0].Then == nil {
				t.Fatal("missing Code close decision")
			}
			external := []byte("external work\n")
			if err := os.WriteFile(ed.Docs.Abs(doc.Path), external, 0o644); err != nil {
				t.Fatal(err)
			}
			ed.Docs.KeepScript(doc)
			journal, revision := doc.Code, doc.Code.Rev()
			recovery, before := codeCloseRecovery(t, ed, root, doc.Path)
			choice := 0
			if action == "discard" {
				choice = 1
			}
			questions[0].Then(choice)
			drainCodeClose(t, h)
			if ed.Docs.Script(doc.Path) != doc || h.panels[doc.Path] != panel || doc.Code != journal ||
				doc.Code.Rev() != revision || !doc.Dirty() || string(doc.Code.Bytes()) != "local work\n" {
				t.Fatal("old Code close decision lost work after a new disk baseline")
			}
			if notice, ok := ed.LastNotice(); !ok || notice.Level != context.LevelWarn {
				t.Fatal("stale Code close decision was not reported")
			}
			if got, err := os.ReadFile(recovery); err != nil || !bytes.Equal(got, before) {
				t.Fatal("old Code close decision removed owned recovery after a new disk baseline", err)
			}
			if got, err := os.ReadFile(ed.Docs.Abs(doc.Path)); err != nil || !bytes.Equal(got, external) {
				t.Fatal("old Code close decision overwrote a new disk baseline", err)
			}
		})
	}
}

func TestCodeCloseAcceptsCurrentDecision(t *testing.T) {
	for _, action := range []string{"save", "discard"} {
		t.Run(action, func(t *testing.T) {
			h, ed, doc, panel, _ := codeCloseFixture(t)
			doc.Code.ReplaceSnapshot([]byte("first edit\n"), false)
			h.requestClose(panel)
			drainCodeClose(t, h)
			questions := ed.TakeQuestions()
			if len(questions) != 1 || questions[0].Then == nil {
				t.Fatal("missing close prompt")
			}
			choice, expected := 0, "first edit\n"
			if action == "discard" {
				choice, expected = 1, "saved text\n"
			}
			questions[0].Then(choice)
			drainCodeClose(t, h)
			if ed.Docs.Script(doc.Path) != nil || h.panels[doc.Path] != nil {
				t.Fatal("current close decision did not close the document")
			}
			if raw, err := os.ReadFile(ed.Docs.Abs(doc.Path)); err != nil || string(raw) != expected {
				t.Fatal("current close decision wrote unexpected source", err)
			}
		})
	}
}
