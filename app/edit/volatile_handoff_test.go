package edit

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/editor/core/session"
	"go.akarpov.ru/aego/scene"
)

// A rejected handoff must preserve current and hidden volatile history.
func TestVolatileHandoffPreservesUnsavedHistory(t *testing.T) {
	for _, branch := range []string{"dirty", "undo", "redo"} {
		t.Run(branch, func(t *testing.T) {
			s, doc, root := volatileHandoffFixture(t)
			if err := doc.Code.AttachVolatile(); err != nil {
				t.Fatal(err)
			}
			if changed, err := doc.Code.ReplaceVolatile(doc.Code.Rev(), []byte("private edit")); err != nil || !changed {
				t.Fatal("cannot prepare private edit", err)
			}
			switch branch {
			case "undo":
				if changed, err := doc.Code.ReplaceVolatile(doc.Code.Rev(), nil); err != nil || !changed {
					t.Fatal("cannot prepare hidden undo", err)
				}
			case "redo":
				if !doc.Code.Undo() {
					t.Fatal("cannot prepare hidden redo")
				}
			}
			if !doc.Code.HasVolatileHistory() || (branch != "dirty" && doc.Dirty()) {
				t.Fatal("wrong initial volatile state")
			}
			before := doc.Code
			rev, text, undo, redo := before.Rev(), bytes.Clone(before.Bytes()), before.CanUndo(), before.CanRedo()
			value, _ := before.Volatile()
			if err := s.App.Handoff(); err == nil {
				t.Fatal("handoff accepted unsaved structured history")
			}
			if s.App.Restarting() || s.App.Play().State() != play.Playing {
				t.Fatal("refused handoff stopped Play or started a restart")
			}
			if doc.Code != before || doc.Code.Rev() != rev || doc.Code.CanUndo() != undo || doc.Code.CanRedo() != redo ||
				!bytes.Equal(doc.Code.Bytes(), text) {
				t.Fatal("refused handoff changed the working journal")
			}
			after, _ := doc.Code.Volatile()
			if !bytes.Equal(after, value) {
				t.Fatal("refused handoff changed the private state")
			}
			if disk, err := os.ReadFile(s.App.Context().Docs.Abs(doc.Path)); err != nil || string(disk) != "saved metadata\n" {
				t.Fatal("refused handoff changed the source metadata", err)
			}
			checkHandoffSentinels(t, root)
			if !s.Step() {
				t.Fatal("editor stopped after refusing handoff")
			}
		})
	}
}

// A preflight before Stop cannot catch edits introduced by its callback.
func TestVolatileHandoffRechecksAfterStop(t *testing.T) {
	for _, branch := range []string{"dirty", "undo", "redo"} {
		t.Run(branch, func(t *testing.T) {
			s, doc, root := volatileHandoffFixture(t)
			var callbackErr error
			s.App.Play().SetBeforeStop(func() {
				callbackErr = doc.Code.AttachVolatile()
				if callbackErr == nil {
					_, callbackErr = doc.Code.ReplaceVolatile(doc.Code.Rev(), []byte("callback edit"))
				}
				if callbackErr == nil && branch == "undo" {
					_, callbackErr = doc.Code.ReplaceVolatile(doc.Code.Rev(), nil)
				}
				if callbackErr == nil && branch == "redo" && !doc.Code.Undo() {
					t.Error("cannot prepare late redo")
				}
			})
			if err := s.App.Handoff(); err == nil {
				t.Fatal("handoff missed structured work introduced by Stop")
			}
			if callbackErr != nil || !doc.Code.HasVolatileHistory() || s.App.Restarting() {
				t.Fatal("late structured work was lost or restart started", callbackErr)
			}
			if (branch == "dirty") != doc.Code.VolatileDirty() || (branch == "undo" && !doc.Code.CanUndo()) ||
				(branch == "redo" && !doc.Code.CanRedo()) {
				t.Fatal("late structured branch was not retained")
			}
			if s.App.Play().State() != play.Stopped {
				t.Fatal("Stop itself cannot be rolled back")
			}
			checkHandoffSentinels(t, root)
		})
	}
}

func TestVolatileHandoffAllowsOrdinaryDirtyText(t *testing.T) {
	s, doc, _ := volatileHandoffFixture(t)
	doc.Code.ReplaceSnapshot([]byte("ordinary unsaved metadata\n"), false)
	if err := s.App.Handoff(); err != nil {
		t.Fatal("ordinary dirty text should still use the existing recovery", err)
	}
	if !s.App.Restarting() || s.App.Play().State() != play.Stopped || !doc.Dirty() ||
		string(doc.Code.Bytes()) != "ordinary unsaved metadata\n" {
		t.Fatal("ordinary handoff changed the unsaved text or failed to restart")
	}
}

func volatileHandoffFixture(t *testing.T) (*Session, *document.ScriptDocument, string) {
	t.Helper()
	p := newProject(t)
	const scenePath = "scenes/handoff-guard.aescene"
	writeScene(t, p, scenePath, func(s *scene.Scene) { s.Create(s.Root(), "Hero") })
	cfg := headless()
	cfg.Supervised = true
	s, err := Open(p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if !s.Step() {
		t.Fatal("headless editor did not start")
	}
	docs := s.App.Context().Docs
	sceneDoc, err := docs.Open(scenePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.App.Play().Start(sceneDoc); err != nil {
		t.Fatal("cannot start isolated Play", err)
	}
	const metadata = "assets/guarded.wav.meta"
	if err := document.WriteAtomic(docs.Abs(metadata), []byte("saved metadata\n")); err != nil {
		t.Fatal(err)
	}
	doc, err := docs.OpenScript(metadata)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(p.Root, filepath.FromSlash(session.Dir))
	if err := os.MkdirAll(filepath.Join(dir, "scenes"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"handoff.ready": "existing ready", "handoff.aetext": "existing handoff", "scenes/owned.aescene": "existing scene"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return s, doc, p.Root
}

func checkHandoffSentinels(t *testing.T, root string) {
	t.Helper()
	dir := filepath.Join(root, filepath.FromSlash(session.Dir))
	for name, want := range map[string]string{"handoff.ready": "existing ready", "handoff.aetext": "existing handoff", "scenes/owned.aescene": "existing scene"} {
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil || string(got) != want {
			t.Fatalf("handoff modified prior %s: %q (%v)", name, got, err)
		}
	}
}
