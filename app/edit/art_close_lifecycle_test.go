package edit

import (
	"bytes"
	"context"
	"image"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/importers/artsource"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/artedit"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/workspace"
	art "go.akarpov.ru/aego/modules/art/document"
)

type artCloseFixture struct {
	session          *Session
	doc              *document.AssetDocument
	model            *artedit.Document
	panel            workspace.Closer
	path, panelID    string
	source, metadata []byte
}

func newArtCloseFixture(t *testing.T) artCloseFixture {
	t.Helper()
	p := newProject(t)
	drawing, err := art.New(16, 16, art.RGBA, art.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	source, err := drawing.Encode()
	drawing.Close()
	if err != nil {
		t.Fatal(err)
	}
	id := ids.NewAssetID()
	imp := artsource.New()
	meta := asset.NewSourceMeta(imp.ID(), imp.Version(), imp.Defaults())
	meta.ID = id
	metadata := asset.MarshalSourceMeta(meta)
	path := filepath.Join(p.Root, "assets", "private.aeart")
	if err := os.WriteFile(path, source, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".meta", metadata, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(p, headless())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	t.Cleanup(func() { _ = s.Engine.Close() })
	if !s.Step() {
		t.Fatal("headless editor did not start")
	}
	ed, ws := s.App.Context(), s.App.Workspace()
	d, err := ed.OpenAsset(id)
	if err != nil || d == nil {
		t.Fatal("cannot open synthetic Art", err)
	}
	model, ok := d.Binding.Model.(*artedit.Document)
	if !ok || model == nil || d.Metadata == nil {
		t.Fatal("Art model or metadata is missing")
	}
	panelID := "render2d.art/" + id.String()
	panel, ok := ws.Panel(panelID)
	if !ok {
		t.Fatal("Art panel is missing")
	}
	return artCloseFixture{s, d, model, panel.(workspace.Closer), path, panelID, source, metadata}
}

func artCloseStroke(t *testing.T, model *artedit.Document, x int, c art.Color) {
	t.Helper()
	if _, err := model.Execute(context.Background(), art.Operation{Kind: "stroke", Points: []image.Point{{X: x, Y: 4}},
		Brush: art.Brush{Size: 1, Paint: art.Paint{Color: c}}}); err != nil {
		t.Fatal("cannot prepare synthetic stroke", err)
	}
}

func (f artCloseFixture) checkDisk(t *testing.T) {
	t.Helper()
	if got, err := os.ReadFile(f.path); err != nil || !bytes.Equal(got, f.source) {
		t.Error("Art close changed the synthetic source", err)
	}
	if got, err := os.ReadFile(f.path + ".meta"); err != nil || !bytes.Equal(got, f.metadata) {
		t.Error("Art close changed synthetic metadata", err)
	}
}

// The new document can be dirty before the original CloseAsset call returns.
func TestArtReopenedPanelSurvivesOldClose(t *testing.T) {
	for _, dirty := range []bool{false, true} {
		t.Run(map[bool]string{false: "clean", true: "dirty"}[dirty], func(t *testing.T) {
			f := newArtCloseFixture(t)
			ed, ws := f.session.App.Context(), f.session.App.Workspace()
			id := f.doc.Asset
			var reopened *document.AssetDocument
			called := false
			unsub := ed.Docs.Subscribe(func(event document.Event) {
				if called || event.Kind != document.EvClosed || event.Doc != f.doc.ID {
					return
				}
				called = true
				var err error
				reopened, err = ed.OpenAsset(id)
				if err != nil || reopened == nil || reopened == f.doc {
					t.Fatal("cannot reopen Art in close callback", err)
				}
				model, ok := reopened.Binding.Model.(*artedit.Document)
				if !ok || model == nil {
					t.Fatal("reopened Art model is missing")
				}
				if dirty {
					artCloseStroke(t, model, 4, art.Color{R: 255, A: 255})
				}
			})
			defer unsub()
			f.panel.RequestClose()
			panel, ok := ws.Panel(f.panelID)
			view, matches := panel.(interface {
				Document() *document.AssetDocument
			})
			if !called || reopened == nil || ed.Docs.AssetDocument(id) != reopened || !ok || !matches || view.Document() != reopened {
				t.Fatal("old close lost the reopened Art document or its panel")
			}
			f.panel.RequestClose()
			if ed.Docs.AssetDocument(id) != reopened || !ws.Visible(f.panelID) || dirty && (!reopened.Dirty() || !reopened.CanUndo()) {
				t.Fatal("stale panel changed reopened Art or its dirty history")
			}
			f.checkDisk(t)
		})
	}
}

func TestArtCloseDecisionRejectsNewerEdits(t *testing.T) {
	for _, change := range []string{"pixels", "metadata", "undo", "history"} {
		for _, choice := range []int{0, 1} {
			t.Run(change+map[int]string{0: "/save", 1: "/discard"}[choice], func(t *testing.T) {
				f := newArtCloseFixture(t)
				ed, ws := f.session.App.Context(), f.session.App.Workspace()
				artCloseStroke(t, f.model, 4, art.Color{R: 255, A: 255})
				f.panel.RequestClose()
				questions := ed.TakeQuestions()
				if len(questions) != 1 || questions[0].Then == nil {
					t.Fatal("dirty close did not request a decision")
				}
				switch change {
				case "pixels":
					artCloseStroke(t, f.model, 5, art.Color{G: 255, A: 255})
				case "metadata":
					f.doc.Metadata.Code.ReplaceSnapshot(append(f.doc.Metadata.Code.Bytes(), '\n'), false)
				case "undo":
					if err := f.model.SessionUndo(); err != nil {
						t.Fatal(err)
					}
				case "history":
					// A history-only change must also invalidate an earlier decision.
					f.model.History.MarkSaved()
				}
				before, revision, err := f.model.Capture(f.model.Session.Frame, art.Albedo)
				if err != nil {
					t.Fatal(err)
				}
				questions[0].Then(choice)
				after, afterRevision, err := f.model.Capture(f.model.Session.Frame, art.Albedo)
				if ed.Docs.AssetDocument(f.doc.Asset) != f.doc || !ws.Visible(f.panelID) || err != nil ||
					afterRevision != revision || !bytes.Equal(before.Pix, after.Pix) {
					t.Fatal("stale decision changed the current Art or its panel", err)
				}
				if change == "undo" && !f.doc.CanRedo() || change == "pixels" && !f.doc.CanUndo() {
					t.Fatal("stale decision lost Art history")
				}
				f.checkDisk(t)
			})
		}
	}
}

func TestArtDiscardRejectsPixelsFromMetadataCallback(t *testing.T) {
	f := newArtCloseFixture(t)
	ed, ws := f.session.App.Context(), f.session.App.Workspace()
	artCloseStroke(t, f.model, 4, art.Color{R: 255, A: 255})
	release := f.doc.Metadata.RetainView()
	defer release()
	f.doc.Metadata.Code.ReplaceSnapshot(append(f.doc.Metadata.Code.Bytes(), '\n'), false)
	f.panel.RequestClose()
	questions := ed.TakeQuestions()
	if len(questions) != 1 || questions[0].Then == nil {
		t.Fatal("dirty close did not request a decision")
	}
	var before *image.NRGBA
	var revision uint64
	called := false
	unsub := ed.Docs.Subscribe(func(event document.Event) {
		if called || event.Kind != document.EvScriptReplaced || event.Doc != f.doc.Metadata.ID {
			return
		}
		called = true
		artCloseStroke(t, f.model, 5, art.Color{G: 255, A: 255})
		var err error
		before, revision, err = f.model.Capture(f.model.Session.Frame, art.Albedo)
		if err != nil {
			t.Fatal(err)
		}
	})
	defer unsub()
	questions[0].Then(1)
	after, afterRevision, err := f.model.Capture(f.model.Session.Frame, art.Albedo)
	if !called || before == nil || ed.Docs.AssetDocument(f.doc.Asset) != f.doc || !ws.Visible(f.panelID) ||
		err != nil || afterRevision != revision || !bytes.Equal(before.Pix, after.Pix) || !f.doc.Dirty() || !f.doc.CanUndo() {
		t.Fatal("discard lost newer pixels or history from metadata callback", err)
	}
	// DiscardScript has already reloaded the metadata; that action is not rolled back.
	if f.doc.Metadata.Dirty() {
		t.Error("fixture metadata was not reloaded before the callback")
	}
	f.checkDisk(t)
}

func TestArtCloseAcceptsCurrentDiscardOrCancel(t *testing.T) {
	for _, choice := range []int{1, 2} {
		t.Run(map[int]string{1: "discard", 2: "cancel"}[choice], func(t *testing.T) {
			f := newArtCloseFixture(t)
			ed, ws := f.session.App.Context(), f.session.App.Workspace()
			artCloseStroke(t, f.model, 4, art.Color{R: 255, A: 255})
			f.panel.RequestClose()
			questions := ed.TakeQuestions()
			if len(questions) != 1 || questions[0].Then == nil {
				t.Fatal("dirty close did not request a decision")
			}
			questions[0].Then(choice)
			if choice == 1 && (ed.Docs.AssetDocument(f.doc.Asset) != nil || ws.Visible(f.panelID)) {
				t.Fatal("current discard did not close Art")
			}
			if choice == 2 && (ed.Docs.AssetDocument(f.doc.Asset) != f.doc || !ws.Visible(f.panelID) || !f.doc.Dirty() || !f.doc.CanUndo()) {
				t.Fatal("cancel did not retain the dirty Art document")
			}
			f.checkDisk(t)
		})
	}
}

func TestArtSaveCallbackPreservesNewerRedoAndRecovery(t *testing.T) {
	for _, branch := range []string{"redo", "recovery"} {
		t.Run(branch, func(t *testing.T) {
			f := newArtCloseFixture(t)
			ed, ws := f.session.App.Context(), f.session.App.Workspace()
			artCloseStroke(t, f.model, 4, art.Color{R: 255, A: 255})
			snapshot, err := f.model.Session.Document.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			saved, err := snapshot.Encode()
			if err != nil {
				t.Fatal(err)
			}
			f.panel.RequestClose()
			q := ed.TakeQuestions()
			if len(q) != 1 || q[0].Then == nil {
				t.Fatal("close decision missing")
			}
			called := false
			var recovery []byte
			off := f.model.History.Subscribe(func() {
				if called {
					return
				}
				called = true
				artCloseStroke(t, f.model, 5, art.Color{G: 255, A: 255})
				if branch == "redo" {
					if err := f.model.SessionUndo(); err != nil || !f.model.History.CanRedo() || f.doc.Dirty() {
						t.Fatal("cannot prepare clean callback Redo", err)
					}
				} else {
					if err := ed.Docs.WriteAssetRecovery(f.doc); err != nil {
						t.Fatal("cannot write newer synthetic recovery", err)
					}
					var err error
					recovery, err = ed.Docs.ReadAssetRecovery(f.doc, 16<<20)
					if err != nil || len(recovery) == 0 {
						t.Fatal("new synthetic recovery missing", err)
					}
				}
			})
			defer off()
			q[0].Then(0)
			if !called || ed.Docs.AssetDocument(f.doc.Asset) != f.doc || !ws.Visible(f.panelID) {
				t.Fatal("Save callback lost the current Art document or its panel")
			}
			if branch == "redo" && !f.model.History.CanRedo() {
				t.Fatal("Save callback lost newer hidden Redo")
			}
			if branch == "recovery" {
				got, err := ed.Docs.ReadAssetRecovery(f.doc, 16<<20)
				if !f.doc.Dirty() || err != nil || !bytes.Equal(got, recovery) {
					t.Fatal("Save lost newer dirty pixels or owned recovery", err)
				}
			}
			if got, err := os.ReadFile(f.path); err != nil || !bytes.Equal(got, saved) {
				t.Fatal("authorized Save source postimage differs", err)
			}
			if got, err := os.ReadFile(f.path + ".meta"); err != nil || !bytes.Equal(got, f.metadata) {
				t.Fatal("Save unexpectedly changed metadata", err)
			}
		})
	}
}

func TestArtCurrentSaveAndClose(t *testing.T) {
	f := newArtCloseFixture(t)
	ed, ws := f.session.App.Context(), f.session.App.Workspace()
	artCloseStroke(t, f.model, 4, art.Color{R: 255, A: 255})
	snapshot, err := f.model.Session.Document.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := snapshot.Encode()
	if err != nil {
		t.Fatal(err)
	}
	f.panel.RequestClose()
	q := ed.TakeQuestions()
	if len(q) != 1 || q[0].Then == nil {
		t.Fatal("close decision missing")
	}
	q[0].Then(0)
	if ed.Docs.AssetDocument(f.doc.Asset) != nil || ws.Has(f.panelID) {
		t.Fatal("unchanged current Save did not close Art")
	}
	if got, err := os.ReadFile(f.path); err != nil || !bytes.Equal(got, saved) {
		t.Fatal("current Save source postimage differs", err)
	}
}

func TestArtSaveKeepsPixelsAddedDuringMetadataCallback(t *testing.T) {
	for _, all := range []bool{false, true} {
		name := "asset"
		if all {
			name = "all"
		}
		t.Run(name, func(t *testing.T) {
			f := newArtCloseFixture(t)
			ed, ws := f.session.App.Context(), f.session.App.Workspace()
			text := f.doc.Metadata.Code
			text.ReplaceSnapshot(append(bytes.Clone(text.Bytes()), '\n'), false)
			metadata := bytes.Clone(text.Bytes())
			called := false
			off := ed.Docs.Subscribe(func(event document.Event) {
				if called || event.Kind != document.EvSourceSaved || event.Doc != f.doc.Metadata.ID {
					return
				}
				called = true
				artCloseStroke(t, f.model, 4, art.Color{R: 255, A: 255})
			})
			defer off()
			var err error
			if all {
				err = ed.Docs.SaveAll()
			} else {
				err = ed.Docs.SaveAsset(f.doc)
			}
			if err == nil || !called || ed.Docs.AssetDocument(f.doc.Asset) != f.doc || !ws.Visible(f.panelID) || !f.doc.Dirty() {
				t.Fatal("Save acknowledged or lost later pixel work", err)
			}
			if got, err := os.ReadFile(f.path); err != nil || !bytes.Equal(got, f.source) {
				t.Fatal("Save unexpectedly published later pixels", err)
			}
			if got, err := os.ReadFile(f.path + ".meta"); err != nil || !bytes.Equal(got, metadata) {
				t.Fatal("authorized metadata Save postimage differs", err)
			}
		})
	}
}

func TestArtSaveAllStillSavesExistingChanges(t *testing.T) {
	f := newArtCloseFixture(t)
	ed := f.session.App.Context()
	text := f.doc.Metadata.Code
	text.ReplaceSnapshot(append(bytes.Clone(text.Bytes()), '\n'), false)
	metadata := bytes.Clone(text.Bytes())
	artCloseStroke(t, f.model, 4, art.Color{R: 255, A: 255})
	snapshot, err := f.model.Session.Document.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	drawing, err := snapshot.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if err := ed.Docs.SaveAll(); err != nil || f.doc.Dirty() {
		t.Fatal("Save All did not save the current drawing and metadata", err)
	}
	if got, err := os.ReadFile(f.path); err != nil || !bytes.Equal(got, drawing) {
		t.Fatal("Save All wrote unexpected drawing", err)
	}
	if got, err := os.ReadFile(f.path + ".meta"); err != nil || !bytes.Equal(got, metadata) {
		t.Fatal("Save All wrote unexpected metadata", err)
	}
}
