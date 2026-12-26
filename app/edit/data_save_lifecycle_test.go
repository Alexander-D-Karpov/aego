package edit

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/dataasset/data"
)

type structuredSaveFixture struct {
	session  *Session
	ed       *context.Editor
	owner    *document.AssetDocument
	abs      string
	original []byte
	set      func(int64) error
	save     func() error
	undo     func() error
	dirty    func() bool
	working  func() []byte
}

// Every source, editor and pending journal used by these tests is private.
func newStructuredSaveFixture(t *testing.T, table, view bool) structuredSaveFixture {
	t.Helper()
	p := newProject(t)
	rel := "assets/private.aedata"
	original := data.WriteDoc(&data.Doc{Type: "createfiletest.Settings", Fields: []aetext.Field{{Name: "value", Value: aetext.Int(1)}}})
	if table {
		rel = "assets/private.aetable"
		original = data.WriteTable(&data.TableDoc{Type: "createfiletest.Settings", Rows: []data.TableRow{{ID: "one", Fields: []aetext.Field{{Name: "value", Value: aetext.Int(1)}}}}})
	}
	abs := filepath.Join(p.Root, filepath.FromSlash(rel))
	if err := os.WriteFile(abs, original, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(p, headless(), createFileModule{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if !s.Step() {
		t.Fatal("cannot start synthetic editor")
	}
	ed := s.App.Context()
	id, ok := ed.Pipeline.Lookup(rel)
	if !ok {
		t.Fatal("synthetic data asset was not scanned")
	}
	batch, err := ed.Pipeline.Import(id)
	if err != nil || batch == nil || len(batch.Failed) != 0 || len(batch.Retry) != 0 {
		t.Fatal("synthetic import failed", batch, err)
	}
	ed.ApplyBatch(batch)
	td, ok := ed.Types.Schema().ByName("createfiletest.Settings")
	if !ok {
		t.Fatal("synthetic type is missing")
	}
	fd, ok := td.Field("value")
	if !ok {
		t.Fatal("synthetic field is missing")
	}
	f := structuredSaveFixture{session: s, ed: ed, abs: abs, original: original}
	if table {
		d, err := s.App.Data().Table(id)
		if err != nil {
			t.Fatal(err)
		}
		f.set = func(v int64) error { return d.Set([]int{0}, fd, schema.Int64(v), true) }
		f.save, f.undo, f.dirty, f.working = func() error { return s.App.Data().SaveTable(d) }, d.Undo, d.Dirty, d.Bytes
	} else {
		d, err := s.App.Data().Doc(id)
		if err != nil {
			t.Fatal(err)
		}
		f.set = func(v int64) error { return d.Set(fd, schema.Int64(v), true) }
		f.save, f.undo, f.dirty, f.working = func() error { return s.App.Data().SaveDoc(d) }, d.Undo, d.Dirty, d.Bytes
	}
	if view {
		if _, err := ed.OpenAsset(id); err != nil {
			t.Fatal(err)
		}
	}
	f.owner = ed.Docs.AssetDocument(id)
	if f.owner == nil || f.owner.Binding.Save == nil {
		t.Fatal("structured owner was not attached")
	}
	return f
}

func structuredCase(table, second bool, label string) string {
	name := "data"
	if table {
		name = "table"
	}
	if second {
		name += "/" + label
	} else {
		name += "/direct"
	}
	return name
}

func TestStructuredSaveAllRejectsLaterWork(t *testing.T) {
	for _, table := range []bool{false, true} {
		for _, view := range []bool{false, true} {
			t.Run(structuredCase(table, view, "workspace"), func(t *testing.T) {
				f := newStructuredSaveFixture(t, table, view)
				if err := f.set(2); err != nil || !f.dirty() {
					t.Fatal("cannot prepare work", err)
				}
				const script = "scripts/private.aes"
				if err := document.WriteAtomic(f.ed.Docs.Abs(script), []byte("before\n")); err != nil {
					t.Fatal(err)
				}
				text, err := f.ed.Docs.OpenScript(script)
				if err != nil {
					t.Fatal(err)
				}
				text.Code.ReplaceSnapshot([]byte("requested\n"), false)
				called := false
				var newer []byte
				off := f.ed.Docs.Subscribe(func(e document.Event) {
					if called || e.Kind != document.EvSourceSaved || e.Doc != text.ID {
						return
					}
					called = true
					if err := f.set(3); err != nil {
						t.Fatal(err)
					}
					newer = bytes.Clone(f.working())
				})
				defer off()
				if err := f.ed.Docs.SaveAll(); err == nil || !called {
					t.Fatal("Save All accepted later work", err)
				}
				if f.ed.Docs.AssetDocument(f.owner.Asset) != f.owner || !f.dirty() || !bytes.Equal(f.working(), newer) {
					t.Fatal("Save All lost later work")
				}
				if got, err := os.ReadFile(f.abs); err != nil || !bytes.Equal(got, f.original) {
					t.Fatal("Save All published later work", err)
				}
			})
		}
	}
}

func TestStructuredSaveRejectsReimportWork(t *testing.T) {
	for _, table := range []bool{false, true} {
		for _, all := range []bool{false, true} {
			t.Run(structuredCase(table, all, "all"), func(t *testing.T) {
				f := newStructuredSaveFixture(t, table, false)
				if err := f.set(2); err != nil || !f.dirty() {
					t.Fatal("cannot prepare work", err)
				}
				requested := bytes.Clone(f.working())
				called := false
				var newer []byte
				previous := f.ed.BeforeSwap
				f.ed.BeforeSwap = func(batch *pipeline.Batch) func() {
					if !called {
						called = true
						if err := f.set(3); err != nil {
							t.Fatal(err)
						}
						newer = bytes.Clone(f.working())
					}
					if previous != nil {
						return previous(batch)
					}
					return nil
				}
				defer func() { f.ed.BeforeSwap = previous }()
				save := f.save
				if all {
					save = f.ed.Docs.SaveAll
				}
				if err := save(); err == nil || !called {
					t.Fatal("Save accepted reimport work", err)
				}
				if !f.dirty() || !bytes.Equal(f.working(), newer) {
					t.Fatal("Save lost reimport work")
				}
				if got, err := os.ReadFile(f.abs); err != nil || !bytes.Equal(got, requested) {
					t.Fatal("authorized save differs", err)
				}
			})
		}
	}
}

func TestStructuredDataCloseDecisions(t *testing.T) {
	for _, name := range []string{"save", "discard", "cancel", "stale-save", "stale-discard"} {
		t.Run(name, func(t *testing.T) {
			f := newStructuredSaveFixture(t, false, true)
			if err := f.set(2); err != nil || !f.dirty() {
				t.Fatal("cannot prepare work", err)
			}
			requested := bytes.Clone(f.working())
			panelID := "asset.document/" + f.owner.Asset.String()
			ws := f.session.App.Workspace()
			panel, ok := ws.Panel(panelID)
			if !ok {
				t.Fatal("Data panel missing")
			}
			closer, ok := panel.(workspace.Closer)
			if !ok {
				t.Fatal("Data panel cannot close")
			}
			closer.RequestClose()
			questions := f.ed.TakeQuestions()
			if len(questions) != 1 || questions[0].Then == nil {
				t.Fatal("close decision missing")
			}
			choice := 0
			if name == "discard" || name == "stale-discard" {
				choice = 1
			} else if name == "cancel" {
				choice = 2
			}
			stale := name == "stale-save" || name == "stale-discard"
			var newer []byte
			if stale {
				if err := f.set(3); err != nil {
					t.Fatal(err)
				}
				newer = bytes.Clone(f.working())
			}
			questions[0].Then(choice)
			wantOpen := stale || name == "cancel"
			if (f.ed.Docs.AssetDocument(f.owner.Asset) == f.owner) != wantOpen || ws.Has(panelID) != wantOpen {
				t.Fatal("wrong close decision")
			}
			if stale && (!f.dirty() || !bytes.Equal(f.working(), newer)) {
				t.Fatal("stale decision lost work")
			}
			wantDisk := f.original
			if name == "save" {
				wantDisk = requested
			}
			if got, err := os.ReadFile(f.abs); err != nil || !bytes.Equal(got, wantDisk) {
				t.Fatal("unexpected source", err)
			}
		})
	}
}

func TestStructuredSaveKeepsUndo(t *testing.T) {
	for _, table := range []bool{false, true} {
		for _, all := range []bool{false, true} {
			t.Run(structuredCase(table, all, "all"), func(t *testing.T) {
				f := newStructuredSaveFixture(t, table, false)
				if err := f.set(2); err != nil || !f.dirty() {
					t.Fatal("cannot prepare work", err)
				}
				requested := bytes.Clone(f.working())
				save := f.save
				if all {
					save = f.ed.Docs.SaveAll
				}
				if err := save(); err != nil || f.dirty() {
					t.Fatal("normal save failed", err)
				}
				if got, err := os.ReadFile(f.abs); err != nil || !bytes.Equal(got, requested) {
					t.Fatal("saved source differs", err)
				}
				if err := f.undo(); err != nil || !f.dirty() {
					t.Fatal("Save lost Undo", err)
				}
			})
		}
	}
}

func TestStructuredSaveRespectsPendingJournal(t *testing.T) {
	for _, table := range []bool{false, true} {
		for _, all := range []bool{false, true} {
			t.Run(structuredCase(table, all, "all"), func(t *testing.T) {
				f := newStructuredSaveFixture(t, table, false)
				if err := f.set(2); err != nil || !f.dirty() {
					t.Fatal("cannot prepare work", err)
				}
				marker := filepath.Join(filepath.Dir(filepath.Dir(f.abs)), ".aego", "source-transactions", "active", "unresolved")
				if err := os.MkdirAll(filepath.Dir(marker), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(marker, []byte("private pending journal"), 0o600); err != nil {
					t.Fatal(err)
				}
				save := f.save
				if all {
					save = f.ed.Docs.SaveAll
				}
				if err := save(); err == nil {
					t.Fatal("pending journal did not block Save")
				}
				if got, err := os.ReadFile(f.abs); err != nil || !bytes.Equal(got, f.original) || !f.dirty() {
					t.Fatal("Save wrote despite pending journal", err)
				}
				if got, err := os.ReadFile(marker); err != nil || string(got) != "private pending journal" {
					t.Fatal("Save changed the pending journal", err)
				}
			})
		}
	}
}

// A conflict decision belongs to the exact model and history that raised it.
func TestStructuredConflictRejectsStaleDecision(t *testing.T) {
	for _, table := range []bool{false, true} {
		for _, action := range []string{"reload", "keep"} {
			for _, changed := range []string{"edit", "undo", "replacement"} {
				name := "data"
				if table {
					name = "table"
				}
				t.Run(name+"/"+action+"/"+changed, func(t *testing.T) {
					f := newStructuredSaveFixture(t, table, true)
					if err := f.set(2); err != nil || !f.dirty() {
						t.Fatal("cannot prepare work", err)
					}
					external := append(bytes.Clone(f.original), '\n')
					if err := os.WriteFile(f.abs, external, 0o644); err != nil {
						t.Fatal(err)
					}
					if err := f.save(); err == nil {
						t.Fatal("external conflict was not detected")
					}
					questions := f.ed.TakeQuestions()
					if len(questions) != 1 || questions[0].Then == nil {
						t.Fatal("external conflict decision missing")
					}
					if changed == "replacement" {
						td, ok := f.ed.Types.Schema().ByName("createfiletest.Settings")
						if !ok {
							t.Fatal("synthetic type missing")
						}
						fd, ok := td.Field("value")
						if !ok {
							t.Fatal("synthetic field missing")
						}
						if table {
							f.session.App.Data().RevertTable(f.owner.Asset)
							d, err := f.session.App.Data().Table(f.owner.Asset)
							if err != nil {
								t.Fatal(err)
							}
							f.set = func(v int64) error { return d.Set([]int{0}, fd, schema.Int64(v), true) }
							f.save, f.dirty, f.working = func() error { return f.session.App.Data().SaveTable(d) }, d.Dirty, d.Bytes
						} else {
							f.session.App.Data().RevertDoc(f.owner.Asset)
							d, err := f.session.App.Data().Doc(f.owner.Asset)
							if err != nil {
								t.Fatal(err)
							}
							f.set = func(v int64) error { return d.Set(fd, schema.Int64(v), true) }
							f.save, f.dirty, f.working = func() error { return f.session.App.Data().SaveDoc(d) }, d.Dirty, d.Bytes
						}
					}
					if err := f.set(3); err != nil {
						t.Fatal("cannot prepare newer work", err)
					}
					if changed == "undo" {
						if err := f.undo(); err != nil || !f.owner.CanRedo() {
							t.Fatal("cannot prepare newer Redo", err)
						}
					}
					if !f.dirty() {
						t.Fatal("fixture must retain unsaved work")
					}
					model, newer := f.owner.Binding.Model, bytes.Clone(f.working())
					choice := 0
					if action == "keep" {
						choice = 1
					}
					count := len(f.ed.Notices())
					questions[0].Then(choice)
					if notice, ok := f.ed.LastNotice(); !ok || len(f.ed.Notices()) <= count || notice.Level != context.LevelWarn {
						t.Fatal("stale conflict decision was not reported")
					}
					if f.ed.Docs.AssetDocument(f.owner.Asset) != f.owner || f.owner.Binding.Model != model || !f.dirty() || !bytes.Equal(f.working(), newer) || changed == "undo" && !f.owner.CanRedo() {
						t.Fatal("stale conflict decision lost newer work or history")
					}
					if action == "keep" && changed != "replacement" {
						if err := f.save(); err == nil {
							t.Fatal("stale Keep authorized overwriting external work")
						}
					}
					if got, err := os.ReadFile(f.abs); err != nil || !bytes.Equal(got, external) {
						t.Fatal("stale conflict decision changed the external source", err)
					}
				})
			}
		}
	}
}

func TestStructuredConflictAcceptsCurrentDecision(t *testing.T) {
	for _, table := range []bool{false, true} {
		for _, action := range []string{"reload", "keep"} {
			name := "data"
			if table {
				name = "table"
			}
			t.Run(name+"/"+action, func(t *testing.T) {
				f := newStructuredSaveFixture(t, table, true)
				if err := f.set(2); err != nil || !f.dirty() {
					t.Fatal("cannot prepare work", err)
				}
				requested, external := bytes.Clone(f.working()), append(bytes.Clone(f.original), '\n')
				if err := os.WriteFile(f.abs, external, 0o644); err != nil {
					t.Fatal(err)
				}
				if err := f.save(); err == nil {
					t.Fatal("external conflict was not detected")
				}
				questions := f.ed.TakeQuestions()
				if len(questions) != 1 || questions[0].Then == nil {
					t.Fatal("external conflict decision missing")
				}
				if action == "keep" {
					questions[0].Then(1)
					if err := f.save(); err != nil {
						t.Fatal("current Keep did not authorize Save", err)
					}
					if got, err := os.ReadFile(f.abs); err != nil || !bytes.Equal(got, requested) {
						t.Fatal("current Keep wrote unexpected source", err)
					}
					return
				}
				model := f.owner.Binding.Model
				questions[0].Then(0)
				if table {
					if _, err := f.session.App.Data().Table(f.owner.Asset); err != nil {
						t.Fatal(err)
					}
				} else if _, err := f.session.App.Data().Doc(f.owner.Asset); err != nil {
					t.Fatal(err)
				}
				if f.owner.Binding.Model == nil || f.owner.Binding.Model == model {
					t.Fatal("current Reload did not replace the model")
				}
				if got, err := os.ReadFile(f.abs); err != nil || !bytes.Equal(got, external) {
					t.Fatal("current Reload changed the external source", err)
				}
			})
		}
	}
}
