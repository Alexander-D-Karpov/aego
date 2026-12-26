package edit

import (
	"bytes"
	"context"
	"encoding/hex"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/artedit"
	edcontext "go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/editor/core/session"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	art "go.akarpov.ru/aego/modules/art/document"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/scene"
)

type handoffStructuredFixture struct {
	session       *Session
	project       *project.Project
	scene         *document.SceneDocument
	owner         *document.AssetDocument
	set           func(int64) error
	dirty         func() bool
	working       func() []byte
	original      []byte
	source        string
	protected     *document.ScriptDocument
	recovery      string
	assetRecovery string
	sessionFiles  map[string]string
}

func isolateHandoffTest(t *testing.T) {
	t.Helper()
	t.Setenv("SDL_AUDIODRIVER", "dummy")
	t.Setenv("SDL_AUDIO_DRIVER", "dummy")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
}

// All projects, source files, recovery copies and handoff sentinels are test-owned.
func newHandoffStructuredFixture(t *testing.T, table bool) handoffStructuredFixture {
	t.Helper()
	p := newProject(t)
	const scenePath = "scenes/structured-handoff.aescene"
	writeScene(t, p, scenePath, func(s *scene.Scene) { s.Create(s.Root(), "Hero") })
	rel := "assets/structured-handoff.aedata"
	original := data.WriteDoc(&data.Doc{Type: "createfiletest.Settings", Fields: []aetext.Field{{Name: "value", Value: aetext.Int(1)}}})
	if table {
		rel = "assets/structured-handoff.aetable"
		original = data.WriteTable(&data.TableDoc{Type: "createfiletest.Settings", Rows: []data.TableRow{{ID: "one", Fields: []aetext.Field{{Name: "value", Value: aetext.Int(1)}}}}})
	}
	source := filepath.Join(p.Root, filepath.FromSlash(rel))
	if err := os.WriteFile(source, original, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := headless()
	cfg.Supervised = true
	s, err := Open(p, cfg, createFileModule{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if !s.Step() {
		t.Fatal("cannot start the supervised editor")
	}
	ed := s.App.Context()
	id, ok := ed.Pipeline.Lookup(rel)
	if !ok {
		t.Fatal("structured asset was not scanned")
	}
	batch, err := ed.Pipeline.Import(id)
	if err != nil || batch == nil || len(batch.Failed) != 0 || len(batch.Retry) != 0 {
		t.Fatal("structured asset import failed", batch, err)
	}
	ed.ApplyBatch(batch)
	td, ok := ed.Types.Schema().ByName("createfiletest.Settings")
	if !ok {
		t.Fatal("test schema missing")
	}
	fd, ok := td.Field("value")
	if !ok {
		t.Fatal("test field missing")
	}
	f := handoffStructuredFixture{session: s, project: p, source: source, original: bytes.Clone(original)}
	if table {
		d, err := s.App.Data().Table(id)
		if err != nil {
			t.Fatal(err)
		}
		f.set = func(v int64) error { return d.Set([]int{0}, fd, schema.Int64(v), true) }
		f.dirty, f.working = d.Dirty, d.Bytes
	} else {
		d, err := s.App.Data().Doc(id)
		if err != nil {
			t.Fatal(err)
		}
		f.set = func(v int64) error { return d.Set(fd, schema.Int64(v), true) }
		f.dirty, f.working = d.Dirty, d.Bytes
	}
	f.owner = ed.Docs.AssetDocument(id)
	if f.owner == nil || f.owner.Binding.Dirty == nil || f.owner.Binding.Recovery != nil || f.dirty() {
		t.Fatal("expected a clean structured owner with no recovery")
	}
	f.scene, err = ed.Docs.Open(scenePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.App.Play().Start(f.scene); err != nil {
		t.Fatal("cannot start isolated Play", err)
	}
	const script = "scripts/handoff-protected.aes"
	if err := document.WriteAtomic(ed.Docs.Abs(script), []byte("saved text\n")); err != nil {
		t.Fatal(err)
	}
	f.protected, err = ed.Docs.OpenScript(script)
	if err != nil {
		t.Fatal(err)
	}
	f.protected.Code.ReplaceSnapshot([]byte("unsaved text\n"), false)
	if _, err := ed.Docs.WriteRecovery(); err != nil {
		t.Fatal("cannot create owned recovery sentinel", err)
	}
	f.recovery = filepath.Join(p.Root, filepath.FromSlash(document.RecoveryDir), hex.EncodeToString([]byte(script))+document.ScriptExt)
	f.assetRecovery = filepath.Join(p.Root, filepath.FromSlash(document.RecoveryDir), "asset-"+id.String()+".recovery")
	if err := os.WriteFile(f.assetRecovery, []byte("unowned asset recovery"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.sessionFiles = map[string]string{"handoff.ready": "previous ready", "handoff.aetext": "previous handoff", "scenes/owned.aescene": "previous scene"}
	dir := filepath.Join(p.Root, filepath.FromSlash(session.Dir))
	if err := os.MkdirAll(filepath.Join(dir, "scenes"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range f.sessionFiles {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f handoffStructuredFixture) checkUnchanged(t *testing.T, working []byte) {
	t.Helper()
	if f.session.App.Context().Docs.AssetDocument(f.owner.Asset) != f.owner || !f.dirty() || !bytes.Equal(f.working(), working) || !f.owner.CanUndo() {
		t.Fatal("refused handoff changed the structured owner, work or Undo")
	}
	f.checkSentinels(t)
}

func (f handoffStructuredFixture) checkSentinels(t *testing.T) {
	t.Helper()
	for file, want := range map[string][]byte{
		f.source:        f.original,
		f.recovery:      []byte("unsaved text\n"),
		f.assetRecovery: []byte("unowned asset recovery"),
	} {
		if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("refused handoff changed %s: %q (%v)", file, got, err)
		}
	}
	for name, want := range f.sessionFiles {
		file := filepath.Join(f.project.Root, filepath.FromSlash(session.Dir), filepath.FromSlash(name))
		if got, err := os.ReadFile(file); err != nil || string(got) != want {
			t.Fatalf("refused handoff changed prior %s: %q (%v)", name, got, err)
		}
	}
}

func TestHandoffRejectsDirtyStructuredOwners(t *testing.T) {
	isolateHandoffTest(t)
	for _, table := range []bool{false, true} {
		name := "data"
		if table {
			name = "table"
		}
		t.Run(name, func(t *testing.T) {
			f := newHandoffStructuredFixture(t, table)
			if err := f.set(2); err != nil || !f.dirty() {
				t.Fatal("cannot prepare unsaved work", err)
			}
			working := bytes.Clone(f.working())
			stopped := false
			f.session.App.Play().SetBeforeStop(func() { stopped = true })
			err := f.session.App.Handoff()
			if err == nil || !strings.Contains(err.Error(), f.owner.Path) {
				t.Fatalf("handoff did not identify the dirty structured asset: %v", err)
			}
			if stopped || f.session.App.Play().State() != play.Playing || f.session.App.Restarting() {
				t.Fatal("preflight refusal stopped Play or began restart")
			}
			f.checkUnchanged(t, working)
			if !f.session.Step() {
				t.Fatal("editor exited after refusing handoff")
			}
		})
	}
}

func TestHandoffRechecksStructuredOwnersAfterStop(t *testing.T) {
	isolateHandoffTest(t)
	for _, table := range []bool{false, true} {
		for _, callback := range []string{"before-stop", "stopped-subscriber"} {
			name := "data"
			if table {
				name = "table"
			}
			t.Run(name+"/"+callback, func(t *testing.T) {
				f := newHandoffStructuredFixture(t, table)
				called := false
				var callbackErr error
				var working []byte
				edit := func() {
					called = true
					callbackErr = f.set(2)
					working = bytes.Clone(f.working())
				}
				if callback == "before-stop" {
					f.session.App.Play().SetBeforeStop(edit)
				} else {
					f.session.App.Play().Subscribe(func(state play.State) {
						if state == play.Stopped {
							edit()
						}
					})
				}
				err := f.session.App.Handoff()
				if err == nil || !strings.Contains(err.Error(), f.owner.Path) || !called || callbackErr != nil {
					t.Fatalf("handoff missed the Stop callback: handoff=%v callback=%v called=%v", err, callbackErr, called)
				}
				if f.session.App.Play().State() != play.Stopped || f.session.App.Restarting() {
					t.Fatal("Stop should remain stopped, but restart must not start")
				}
				f.checkUnchanged(t, working)
				if !f.session.Step() {
					t.Fatal("editor exited after refusing late work")
				}
			})
		}
	}
}

func TestHandoffRejectsUnknownStructuredRecovery(t *testing.T) {
	isolateHandoffTest(t)
	for _, name := range []string{"no-recovery", "recovery-callback", "unreportable"} {
		t.Run(name, func(t *testing.T) {
			f := newHandoffStructuredFixture(t, false)
			docs := f.session.App.Context().Docs
			other, err := docs.NewTransientAsset(ids.NewAssetID(), "unsaved-other", "test.other", asset.ArtData, document.View|document.EditSource)
			if err != nil {
				t.Fatal(err)
			}
			if name == "unreportable" {
				other.Binding.Model = &struct{}{}
			} else {
				other.Binding.Dirty = func() bool { return true }
			}
			calls := 0
			if name == "recovery-callback" {
				other.Binding.Recovery = func() ([]byte, error) { calls++; return []byte("not yet persisted"), nil }
			}
			if err := f.session.App.Handoff(); err == nil || !strings.Contains(err.Error(), other.Path) {
				t.Fatalf("handoff accepted unknown structured owner: %v", err)
			}
			if calls != 0 || docs.AssetDocument(other.Asset) != other || name != "unreportable" && !other.Dirty() || f.session.App.Restarting() || f.session.App.Play().State() != play.Playing {
				t.Fatal("preflight invoked recovery or changed the owner")
			}
			f.checkSentinels(t)
		})
	}
}

func TestHandoffRejectsOwnerOpenedByStop(t *testing.T) {
	isolateHandoffTest(t)
	f := newHandoffStructuredFixture(t, false)
	docs := f.session.App.Context().Docs
	var other *document.AssetDocument
	var callbackErr error
	f.session.App.Play().SetBeforeStop(func() {
		other, callbackErr = docs.NewTransientAsset(ids.NewAssetID(), "late-structured", "test.other", asset.ArtData, document.View|document.EditSource)
		if callbackErr == nil {
			other.Binding.Dirty = func() bool { return true }
		}
	})
	if err := f.session.App.Handoff(); err == nil || other == nil || !strings.Contains(err.Error(), other.Path) || callbackErr != nil {
		t.Fatalf("handoff missed the newly opened owner: handoff=%v callback=%v", err, callbackErr)
	}
	if docs.AssetDocument(other.Asset) != other || !other.Dirty() || f.session.App.Restarting() || f.session.App.Play().State() != play.Stopped {
		t.Fatal("handoff lost the new owner or began restart")
	}
	f.checkSentinels(t)
}

func TestHandoffRejectsDirtyArtOwner(t *testing.T) {
	isolateHandoffTest(t)
	for _, when := range []string{"before", "stop"} {
		t.Run(when, func(t *testing.T) {
			f := newHandoffStructuredFixture(t, false)
			docs := f.session.App.Context().Docs
			owner, err := docs.NewTransientAsset(ids.NewAssetID(), "unsaved-art", "test.art", asset.ArtData, document.View|document.EditSource)
			if err != nil {
				t.Fatal(err)
			}
			pixels, err := art.New(16, 16, art.RGBA, art.DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			model, err := artedit.BindNew(docs, owner, pixels, "synthetic-handoff-art", func() error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { f.session.Close(); model.Close() })
			called := false
			var before []byte
			var revision uint64
			edit := func() {
				called = true
				if _, err := model.Execute(context.Background(), art.Operation{Kind: "stroke", Points: []image.Point{{X: 4, Y: 4}},
					Brush: art.Brush{Size: 1, Paint: art.Paint{Color: art.Color{R: 255, A: 255}}}}); err != nil {
					t.Fatal("cannot prepare synthetic Art stroke", err)
				}
				image, rev, err := model.Capture(model.Session.Frame, art.Albedo)
				if err != nil {
					t.Fatal(err)
				}
				before, revision = bytes.Clone(image.Pix), rev
			}
			if when == "stop" {
				f.session.App.Play().SetBeforeStop(edit)
			} else {
				edit()
			}
			err = f.session.App.Handoff()
			if err == nil || !strings.Contains(err.Error(), owner.Path) || !called {
				t.Fatalf("handoff accepted dirty Art: %v", err)
			}
			image, rev, err := model.Capture(model.Session.Frame, art.Albedo)
			if err != nil || !bytes.Equal(image.Pix, before) || rev != revision || !owner.Dirty() || !owner.CanUndo() ||
				docs.AssetDocument(owner.Asset) != owner || f.session.App.Restarting() {
				t.Fatal("refused handoff changed the dirty drawing or its history", err)
			}
			if when == "before" && f.session.App.Play().State() != play.Playing || when == "stop" && f.session.App.Play().State() != play.Stopped {
				t.Fatal("unexpected Play state after refused handoff")
			}
			f.checkSentinels(t)
		})
	}
}

// Exercise the supervisor's real restart-request path, not just Handoff.
func TestSupervisedHandoffRejectsDirtyStructuredOwners(t *testing.T) {
	isolateHandoffTest(t)
	for _, table := range []bool{false, true} {
		name := "data"
		if table {
			name = "table"
		}
		t.Run(name, func(t *testing.T) {
			f := newHandoffStructuredFixture(t, table)
			if err := f.set(2); err != nil || !f.dirty() {
				t.Fatal("cannot prepare unsaved work", err)
			}
			working := bytes.Clone(f.working())
			if err := session.RequestRestart(f.project.Root); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(4 * time.Second)
			for session.RestartRequested(f.project.Root) && time.Now().Before(deadline) {
				if !f.session.Step() {
					t.Fatal("supervised restart exited despite dirty structured work")
				}
			}
			if session.RestartRequested(f.project.Root) {
				t.Fatal("supervisor request was not processed")
			}
			notice, ok := f.session.App.Context().LastNotice()
			if !ok || notice.Level != edcontext.LevelError || !strings.Contains(i18n.EnglishOf(notice.Text), f.owner.Path) {
				t.Fatalf("failed handoff was not reported: %+v", notice)
			}
			if f.session.App.Restarting() || f.session.App.Play().State() != play.Playing {
				t.Fatal("refused supervised handoff stopped Play or began restart")
			}
			f.checkUnchanged(t, working)
		})
	}
}

func TestHandoffAllowsCleanOtherStructuredOwner(t *testing.T) {
	isolateHandoffTest(t)
	f := newHandoffStructuredFixture(t, false)
	docs := f.session.App.Context().Docs
	other, err := docs.NewTransientAsset(ids.NewAssetID(), "clean-other", "test.other", asset.ArtData, document.View|document.EditSource)
	if err != nil {
		t.Fatal(err)
	}
	other.Binding.Model = &struct{}{}
	other.Binding.Dirty = func() bool { return false }
	calls := 0
	other.Binding.Recovery = func() ([]byte, error) { calls++; return []byte("not needed"), nil }
	if err := f.session.App.Handoff(); err != nil {
		t.Fatal("handoff rejected a clean structured owner", err)
	}
	if calls != 0 || docs.AssetDocument(other.Asset) != other || !f.session.App.Restarting() {
		t.Fatal("handoff changed the clean owner or invoked its recovery")
	}
}

func TestHandoffAllowsCleanStructuredAndDirtyTextScene(t *testing.T) {
	isolateHandoffTest(t)
	for _, table := range []bool{false, true} {
		name := "data"
		if table {
			name = "table"
		}
		t.Run(name, func(t *testing.T) {
			f := newHandoffStructuredFixture(t, table)
			sc := f.scene.Scene()
			hero := sc.ID(sc.Find(sc.Root(), "Hero"))
			if err := f.scene.Props.Rename(nil, hero, "Unsaved Hero"); err != nil || !f.scene.Dirty() || !f.protected.Dirty() {
				t.Fatal("cannot prepare ordinary dirty scene and text", err)
			}
			// Handoff must recover the newer text, not just the earlier sentinel.
			f.protected.Code.ReplaceSnapshot([]byte("newer unsaved text\n"), false)
			if err := f.session.App.Handoff(); err != nil {
				t.Fatal("handoff rejected supported ordinary work", err)
			}
			if !f.session.App.Restarting() || f.session.App.Play().State() != play.Stopped || f.dirty() {
				t.Fatal("handoff changed the clean structured owner or did not start restart")
			}
			f.session.Close()
			cfg := headless()
			cfg.Supervised = true
			again, err := Open(f.project, cfg, createFileModule{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(again.Close)
			if !again.Step() {
				t.Fatal("restarted editor did not start")
			}
			docs := again.App.Context().Docs
			d := docs.Find(f.scene.Path)
			if d == nil || !d.Dirty() || d.Scene().Find(d.Scene().Root(), "Unsaved Hero").IsZero() {
				t.Fatal("ordinary dirty scene was not restored")
			}
			text := docs.Script(f.protected.Path)
			if text == nil || !text.Dirty() || string(text.Code.Bytes()) != "newer unsaved text\n" {
				t.Fatal("ordinary dirty text was not restored")
			}
		})
	}
}
