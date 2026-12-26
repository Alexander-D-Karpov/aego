package edit

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	edcontext "go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/editor/core/session"
	"go.akarpov.ru/aego/engine/i18n"
)

func TestHandoffRejectsDirtyDetachedDataModels(t *testing.T) {
	isolateHandoffTest(t)
	for _, table := range []bool{false, true} {
		for _, when := range []string{"before", "stop"} {
			name := "data"
			if table {
				name = "table"
			}
			t.Run(name+"/"+when, func(t *testing.T) {
				f := newHandoffStructuredFixture(t, table)
				docs := f.session.App.Context().Docs
				if err := docs.CloseAsset(f.owner.Asset, false); err != nil || docs.AssetDocument(f.owner.Asset) != nil {
					t.Fatal("cannot close the clean asset", err)
				}
				var working []byte
				var editErr error
				called := false
				edit := func() {
					called = true
					editErr = f.set(2)
					working = bytes.Clone(f.working())
				}
				if when == "before" {
					edit()
				} else {
					f.session.App.Play().SetBeforeStop(edit)
				}
				err := f.session.App.Handoff()
				if err == nil || !strings.Contains(err.Error(), f.owner.Path) || !called || editErr != nil {
					t.Fatalf("handoff missed detached work: handoff=%v edit=%v called=%v", err, editErr, called)
				}
				if docs.AssetDocument(f.owner.Asset) != nil || !f.dirty() || !bytes.Equal(f.working(), working) || !f.owner.CanUndo() || f.session.App.Restarting() {
					t.Fatal("refused handoff changed detached work or its history")
				}
				want := play.Playing
				if when == "stop" {
					want = play.Stopped
				}
				if f.session.App.Play().State() != want {
					t.Fatal("unexpected Play state after refused handoff")
				}
				f.checkSentinels(t)
				if !f.session.Step() || docs.AssetDocument(f.owner.Asset) != nil || !f.dirty() || !bytes.Equal(f.working(), working) {
					t.Fatal("editor did not retain detached work after refusal")
				}
			})
		}
	}
}

func TestSupervisedHandoffRejectsDirtyDetachedData(t *testing.T) {
	isolateHandoffTest(t)
	for _, table := range []bool{false, true} {
		name := "data"
		if table {
			name = "table"
		}
		t.Run(name, func(t *testing.T) {
			f := newHandoffStructuredFixture(t, table)
			docs := f.session.App.Context().Docs
			if err := docs.CloseAsset(f.owner.Asset, false); err != nil {
				t.Fatal(err)
			}
			if err := f.set(2); err != nil || !f.dirty() {
				t.Fatal("cannot prepare detached work", err)
			}
			working := bytes.Clone(f.working())
			if err := session.RequestRestart(f.project.Root); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(4 * time.Second)
			for session.RestartRequested(f.project.Root) && time.Now().Before(deadline) {
				if !f.session.Step() {
					t.Fatal("supervised restart exited despite detached work")
				}
			}
			notice, ok := f.session.App.Context().LastNotice()
			if session.RestartRequested(f.project.Root) || !ok || notice.Level != edcontext.LevelError || !strings.Contains(i18n.EnglishOf(notice.Text), f.owner.Path) {
				t.Fatalf("failed handoff was not reported: %+v", notice)
			}
			if docs.AssetDocument(f.owner.Asset) != nil || !f.dirty() || !bytes.Equal(f.working(), working) || !f.owner.CanUndo() || f.session.App.Restarting() || f.session.App.Play().State() != play.Playing {
				t.Fatal("supervised refusal changed detached work or stopped Play")
			}
			f.checkSentinels(t)
		})
	}
}

func TestHandoffRechecksDetachedDataAfterOwnerCallback(t *testing.T) {
	isolateHandoffTest(t)
	for _, table := range []bool{false, true} {
		name := "data"
		if table {
			name = "table"
		}
		t.Run(name, func(t *testing.T) {
			f := newHandoffStructuredFixture(t, table)
			docs := f.session.App.Context().Docs
			if err := docs.CloseAsset(f.owner.Asset, false); err != nil {
				t.Fatal(err)
			}
			other, err := docs.NewTransientAsset(ids.NewAssetID(), "handoff-callback", "test.other", asset.ArtData, document.View|document.EditSource)
			if err != nil {
				t.Fatal(err)
			}
			called := false
			var editErr error
			other.Binding.Dirty = func() bool {
				if !called {
					called = true
					editErr = f.set(2)
				}
				return false
			}
			if err := f.session.App.Handoff(); err == nil || !strings.Contains(err.Error(), f.owner.Path) || !called || editErr != nil {
				t.Fatalf("handoff missed a detached edit from an owner callback: handoff=%v edit=%v called=%v", err, editErr, called)
			}
			if docs.AssetDocument(f.owner.Asset) != nil || !f.dirty() || !f.owner.CanUndo() || f.session.App.Restarting() || f.session.App.Play().State() != play.Playing {
				t.Fatal("refused handoff changed detached work or stopped Play")
			}
			f.checkSentinels(t)
		})
	}
}

func TestHandoffChecksDetachedDataBeforeOwnerCallbacks(t *testing.T) {
	isolateHandoffTest(t)
	for _, table := range []bool{false, true} {
		name := "data"
		if table {
			name = "table"
		}
		t.Run(name, func(t *testing.T) {
			f := newHandoffStructuredFixture(t, table)
			docs := f.session.App.Context().Docs
			if err := docs.CloseAsset(f.owner.Asset, false); err != nil {
				t.Fatal(err)
			}
			if err := f.set(2); err != nil || !f.dirty() {
				t.Fatal("cannot prepare detached work", err)
			}
			working := bytes.Clone(f.working())
			other, err := docs.NewTransientAsset(ids.NewAssetID(), "handoff-callback", "test.other", asset.ArtData, document.View|document.EditSource)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			other.Binding.Dirty = func() bool { calls++; return false }
			if err := f.session.App.Handoff(); err == nil || !strings.Contains(err.Error(), f.owner.Path) || calls != 0 {
				t.Fatalf("handoff did not preflight detached work: handoff=%v callbacks=%d", err, calls)
			}
			if docs.AssetDocument(f.owner.Asset) != nil || !f.dirty() || !bytes.Equal(f.working(), working) || f.session.App.Restarting() || f.session.App.Play().State() != play.Playing {
				t.Fatal("preflight changed detached work or stopped Play")
			}
			f.checkSentinels(t)
		})
	}
}

func TestHandoffAllowsCleanDetachedDataModels(t *testing.T) {
	isolateHandoffTest(t)
	for _, table := range []bool{false, true} {
		name := "data"
		if table {
			name = "table"
		}
		t.Run(name, func(t *testing.T) {
			f := newHandoffStructuredFixture(t, table)
			docs := f.session.App.Context().Docs
			if err := docs.CloseAsset(f.owner.Asset, false); err != nil {
				t.Fatal(err)
			}
			before := bytes.Clone(f.working())
			if err := f.session.App.Handoff(); err != nil {
				t.Fatalf("handoff rejected a clean detached model: %v", err)
			}
			if docs.AssetDocument(f.owner.Asset) != nil || f.dirty() || !bytes.Equal(before, f.working()) || !f.session.App.Restarting() {
				t.Fatal("handoff changed the clean detached model")
			}
		})
	}
}
