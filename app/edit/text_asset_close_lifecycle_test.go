package edit

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/importers/preset"
	textureimport "go.akarpov.ru/aego/asset/importers/texture"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/particles"
)

type textAssetCloseFixture struct {
	s                *Session
	doc              *document.AssetDocument
	journal          *document.ScriptDocument
	panel            workspace.Closer
	panelID, path    string
	source, metadata []byte
}

// All inputs and any recovery files are confined to a temporary project.
func newTextAssetCloseFixture(t *testing.T, kind string) textAssetCloseFixture {
	t.Helper()
	p, id := newProject(t), ids.NewAssetID()
	var source, metadata []byte
	var path, handler string
	switch kind {
	case "image":
		img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
		for y := range 8 {
			for x := range 8 {
				img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 20), G: uint8(y * 20), B: 40, A: 255})
			}
		}
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			t.Fatal(err)
		}
		source = out.Bytes()
		imp := textureimport.New()
		m := asset.NewSourceMeta(imp.ID(), imp.Version(), imp.Defaults())
		m.ID, m.Settings["role"] = id, aetext.String("height")
		metadata = asset.MarshalSourceMeta(m)
		path, handler = "assets/private-height.png", "render2d.image"
	case "preset":
		var err error
		source, err = particles.PresetSource("Dust")
		if err != nil {
			t.Fatal(err)
		}
		imp := preset.New()
		m := asset.NewSourceMeta(imp.ID(), imp.Version(), imp.Defaults())
		m.ID = id
		metadata = asset.MarshalSourceMeta(m)
		path, handler = "assets/private.aepreset", "particles.preset"
	default:
		t.Fatal("unknown fixture kind")
	}
	abs := filepath.Join(p.Root, filepath.FromSlash(path))
	if err := os.WriteFile(abs, source, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs+".meta", metadata, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(p, headless())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	t.Cleanup(func() { _ = s.Engine.Close() })
	if !s.Step() {
		t.Fatal("editor did not start")
	}
	batch, err := s.Pipeline.ImportAll()
	if err != nil || batch == nil || len(batch.Failed) != 0 || len(batch.Retry) != 0 {
		t.Fatalf("synthetic import: %+v, %v", batch, err)
	}
	d, err := s.App.Context().OpenAsset(id)
	if err != nil || d == nil || d.Handler != handler {
		t.Fatalf("cannot open synthetic %s: %+v, %v", kind, d, err)
	}
	journal := textAssetJournal(d, kind)
	panelID := handler + "/" + id.String()
	panel, ok := s.App.Workspace().Panel(panelID)
	closer, canClose := panel.(workspace.Closer)
	if journal == nil || journal.Code == nil || !ok || !canClose {
		t.Fatal("text journal or panel unavailable")
	}
	return textAssetCloseFixture{s, d, journal, closer, panelID, abs, source, metadata}
}

func textAssetJournal(d *document.AssetDocument, kind string) *document.ScriptDocument {
	if kind == "preset" {
		return d.Source
	}
	return d.Metadata
}

func textCloseEdit(d *document.ScriptDocument, suffix string) {
	d.Code.ReplaceSnapshot(append(bytes.Clone(d.Code.Bytes()), []byte(suffix)...), false)
}

func (f textAssetCloseFixture) checkDisk(t *testing.T, source, metadata []byte) {
	t.Helper()
	if got, err := os.ReadFile(f.path); err != nil || !bytes.Equal(got, source) {
		t.Fatal("synthetic source changed unexpectedly", err)
	}
	if got, err := os.ReadFile(f.path + ".meta"); err != nil || !bytes.Equal(got, metadata) {
		t.Fatal("synthetic metadata changed unexpectedly", err)
	}
}

func TestTextAssetReopenDuringClose(t *testing.T) {
	for _, spec := range []struct {
		kind, when string
		dirty      bool
	}{{"image", "closed", false}, {"image", "closed", true}, {"image", "replaced", false},
		{"image", "replaced", true}, {"preset", "closed", true}, {"preset", "replaced", true}} {
		label := spec.kind + "/" + spec.when
		if spec.dirty {
			label += "/dirty"
		} else {
			label += "/clean"
		}
		t.Run(label, func(t *testing.T) {
			f := newTextAssetCloseFixture(t, spec.kind)
			ed, ws := f.s.App.Context(), f.s.App.Workspace()
			if spec.when == "replaced" {
				release := f.journal.RetainView()
				defer release()
				textCloseEdit(f.journal, "\n")
			}
			var reopened *document.AssetDocument
			called := false
			off := ed.Docs.Subscribe(func(event document.Event) {
				match := spec.when == "closed" && event.Kind == document.EvClosed && event.Doc == f.doc.ID ||
					spec.when == "replaced" && event.Kind == document.EvScriptReplaced && event.Doc == f.journal.ID
				if called || !match {
					return
				}
				called = true
				if spec.when == "replaced" {
					if err := ed.Docs.CloseAsset(f.doc.Asset, false); err != nil {
						t.Fatal("cannot close original in callback", err)
					}
				}
				var err error
				reopened, err = ed.OpenAsset(f.doc.Asset)
				if err != nil || reopened == nil || reopened == f.doc {
					t.Fatal("cannot reopen asset", err)
				}
				if spec.dirty {
					textCloseEdit(textAssetJournal(reopened, spec.kind), "\n  \n")
				}
			})
			defer off()
			f.panel.RequestClose()
			if spec.when == "replaced" {
				q := ed.TakeQuestions()
				if len(q) != 1 || q[0].Then == nil {
					t.Fatal("close decision missing")
				}
				q[0].Then(1)
			}
			panel, ok := ws.Panel(f.panelID)
			view, matches := panel.(interface {
				Document() *document.AssetDocument
			})
			if !called || reopened == nil || ed.Docs.AssetDocument(f.doc.Asset) != reopened || !ok || !matches || view.Document() != reopened {
				t.Fatal("old close lost the reopened document or panel")
			}
			f.panel.RequestClose()
			journal := textAssetJournal(reopened, spec.kind)
			if ed.Docs.AssetDocument(f.doc.Asset) != reopened || !ws.Visible(f.panelID) ||
				spec.dirty && (!journal.Dirty() || !journal.Code.CanUndo()) {
				t.Fatal("stale panel changed the reopened document or its history")
			}
			f.checkDisk(t, f.source, f.metadata)
		})
	}
}

func TestTextAssetCloseRejectsStaleDecision(t *testing.T) {
	for _, kind := range []string{"image", "preset"} {
		for _, choice := range []int{0, 1} {
			label := kind + "/save"
			if choice == 1 {
				label = kind + "/discard"
			}
			t.Run(label, func(t *testing.T) {
				f := newTextAssetCloseFixture(t, kind)
				ed, ws := f.s.App.Context(), f.s.App.Workspace()
				textCloseEdit(f.journal, "\n")
				f.panel.RequestClose()
				q := ed.TakeQuestions()
				if len(q) != 1 || q[0].Then == nil {
					t.Fatal("close decision missing")
				}
				textCloseEdit(f.journal, "\n  \n")
				before := bytes.Clone(f.journal.Code.Bytes())
				q[0].Then(choice)
				if ed.Docs.AssetDocument(f.doc.Asset) != f.doc || !ws.Visible(f.panelID) ||
					!f.journal.Dirty() || !f.journal.Code.CanUndo() || !bytes.Equal(before, f.journal.Code.Bytes()) {
					t.Fatal("stale decision lost newer text, Undo or the panel")
				}
				f.checkDisk(t, f.source, f.metadata)
			})
		}
	}
}

func TestTextAssetCurrentCloseChoices(t *testing.T) {
	for _, kind := range []string{"image", "preset"} {
		for _, choice := range []int{0, 1, 2} {
			labels := [...]string{"save", "discard", "cancel"}
			t.Run(kind+"/"+labels[choice], func(t *testing.T) {
				f := newTextAssetCloseFixture(t, kind)
				ed, ws := f.s.App.Context(), f.s.App.Workspace()
				textCloseEdit(f.journal, "\n")
				saved := bytes.Clone(f.journal.Code.Bytes())
				f.panel.RequestClose()
				q := ed.TakeQuestions()
				if len(q) != 1 || len(q[0].Buttons) != 3 || q[0].Then == nil {
					t.Fatal("normal close decision missing")
				}
				q[0].Then(choice)
				if choice == 2 {
					if ed.Docs.AssetDocument(f.doc.Asset) != f.doc || !ws.Visible(f.panelID) || !f.journal.Dirty() || !f.journal.Code.CanUndo() {
						t.Fatal("cancel lost current work")
					}
				} else if ed.Docs.AssetDocument(f.doc.Asset) != nil || ws.Has(f.panelID) {
					t.Fatal("current Save/Discard did not close")
				}
				source, metadata := f.source, f.metadata
				if choice == 0 && kind == "image" {
					metadata = saved
				} else if choice == 0 {
					source = saved
				}
				f.checkDisk(t, source, metadata)
			})
		}
	}
}

func TestTextAssetVolatileCloseChoices(t *testing.T) {
	for _, kind := range []string{"image", "preset"} {
		for _, decision := range []string{"cancel", "stale", "discard"} {
			t.Run(kind+"/"+decision, func(t *testing.T) {
				f := newTextAssetCloseFixture(t, kind)
				ed, ws, code := f.s.App.Context(), f.s.App.Workspace(), f.journal.Code
				if err := code.AttachVolatile(); err != nil {
					t.Fatal(err)
				}
				if changed, err := code.ReplaceVolatile(code.Rev(), []byte("private state")); err != nil || !changed || !code.Undo() {
					t.Fatal("cannot prepare clean hidden Redo", err)
				}
				f.panel.RequestClose()
				f.panel.RequestClose()
				q := ed.TakeQuestions()
				if len(q) != 1 || len(q[0].Buttons) != 2 || !q[0].SafeChoice || q[0].Then == nil {
					t.Fatal("structured history requires one safe decision")
				}
				if decision == "stale" {
					if changed, err := code.ReplaceVolatile(code.Rev(), []byte("newer state")); err != nil || !changed {
						t.Fatal("cannot prepare newer state", err)
					}
				}
				rev, redo := code.Rev(), code.CanRedo()
				value, _ := code.Volatile()
				value = bytes.Clone(value)
				choice := 0
				if decision == "cancel" {
					choice = 1
				}
				q[0].Then(choice)
				if decision == "discard" {
					if ed.Docs.AssetDocument(f.doc.Asset) != nil || ws.Has(f.panelID) {
						t.Fatal("explicit structured discard did not close")
					}
				} else {
					after, _ := code.Volatile()
					if ed.Docs.AssetDocument(f.doc.Asset) != f.doc || !ws.Visible(f.panelID) || f.journal.Code != code ||
						code.Rev() != rev || code.CanRedo() != redo || !code.HasVolatileHistory() || !bytes.Equal(value, after) {
						t.Fatal("canceled or stale discard lost structured work")
					}
				}
				f.checkDisk(t, f.source, f.metadata)
			})
		}
	}
}

func TestImagePendingCloseSaveAndUndo(t *testing.T) {
	for _, undo := range []bool{false, true} {
		label := "save"
		if undo {
			label = "undo"
		}
		t.Run(label, func(t *testing.T) {
			f := newTextAssetCloseFixture(t, "image")
			ed, ws := f.s.App.Context(), f.s.App.Workspace()
			meta, err := asset.ParseSourceMeta(f.metadata, f.path+".meta")
			if err != nil {
				t.Fatal(err)
			}
			meta.Settings["generate_normal"] = aetext.Bool(true)
			want := asset.MarshalSourceMeta(meta)
			f.journal.Code.ReplaceSnapshot(want, false)
			f.panel.RequestClose()
			q := ed.TakeQuestions()
			if len(q) != 1 || q[0].Then == nil {
				t.Fatal("close decision missing")
			}
			q[0].Then(0)
			if !f.journal.Dirty() {
				t.Fatal("fixture did not start asynchronous preparation")
			}
			if undo {
				if !f.journal.Code.Undo() || f.journal.Dirty() || !f.journal.Code.CanRedo() || !f.s.Step() {
					t.Fatal("cannot prepare clean newer Undo/Redo")
				}
				if ed.Docs.AssetDocument(f.doc.Asset) != f.doc || !ws.Visible(f.panelID) || !f.journal.Code.CanRedo() {
					t.Fatal("stale pending Save discarded the newer Redo")
				}
				f.checkDisk(t, f.source, f.metadata)
				return
			}
			deadline := time.Now().Add(8 * time.Second)
			for ed.Docs.AssetDocument(f.doc.Asset) != nil && time.Now().Before(deadline) {
				if !f.s.Step() {
					t.Fatal("editor stopped")
				}
				runtime.Gosched()
				time.Sleep(time.Millisecond)
			}
			if ed.Docs.AssetDocument(f.doc.Asset) != nil || ws.Has(f.panelID) {
				t.Fatal("unchanged pending Save did not complete and close")
			}
			f.checkDisk(t, f.source, want)
		})
	}
}

func TestTextAssetSaveCallbackPreservesNewerRedo(t *testing.T) {
	for _, kind := range []string{"image", "preset"} {
		t.Run(kind, func(t *testing.T) {
			f := newTextAssetCloseFixture(t, kind)
			ed, ws := f.s.App.Context(), f.s.App.Workspace()
			textCloseEdit(f.journal, "\n")
			saved := bytes.Clone(f.journal.Code.Bytes())
			f.panel.RequestClose()
			questions := ed.TakeQuestions()
			if len(questions) != 1 || questions[0].Then == nil {
				t.Fatal("close decision missing")
			}
			called := false
			off := ed.Docs.Subscribe(func(event document.Event) {
				if called || event.Kind != document.EvSourceSaved || event.Doc != f.journal.ID {
					return
				}
				called = true
				textCloseEdit(f.journal, "\n  \n")
				if !f.journal.Code.Undo() || !f.journal.Code.CanRedo() || f.journal.Dirty() {
					t.Fatal("cannot prepare clean callback Redo")
				}
			})
			defer off()
			questions[0].Then(0)
			if !called || ed.Docs.AssetDocument(f.doc.Asset) != f.doc || !ws.Visible(f.panelID) || !f.journal.Code.CanRedo() {
				t.Fatal("Save callback lost the newer Redo or panel")
			}
			source, metadata := f.source, f.metadata
			if kind == "image" {
				metadata = saved
			} else {
				source = saved
			}
			f.checkDisk(t, source, metadata)
		})
	}
}
