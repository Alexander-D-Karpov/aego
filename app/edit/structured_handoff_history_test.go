package edit

import (
	"bytes"
	"fmt"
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

func TestHandoffRejectsCleanDataHistory(t *testing.T) {
	isolateHandoffTest(t)
	for _, table := range []bool{false, true} {
		for _, detached := range []bool{false, true} {
			for _, branch := range []string{"undo", "redo"} {
				for _, when := range []string{"before", "stop"} {
					name := "data"
					if table {
						name = "table"
					}
					if detached {
						name += "/detached"
					} else {
						name += "/open"
					}
					t.Run(name+"/"+branch+"/"+when, func(t *testing.T) {
						f := newHandoffStructuredFixture(t, table)
						docs := f.session.App.Context().Docs
						if detached {
							if err := docs.CloseAsset(f.owner.Asset, false); err != nil {
								t.Fatal("cannot close the clean asset", err)
							}
						}
						initial := bytes.Clone(f.working())
						called := false
						var prepareErr error
						prepare := func() {
							called = true
							prepareErr = f.set(2)
							if prepareErr == nil {
								if branch == "undo" {
									prepareErr = f.set(1)
								} else if f.owner.Binding.Undo == nil {
									prepareErr = fmt.Errorf("missing structured undo")
								} else {
									prepareErr = f.owner.Binding.Undo()
								}
							}
							if prepareErr == nil && (f.dirty() || !bytes.Equal(initial, f.working()) ||
								f.owner.CanUndo() != (branch == "undo") || f.owner.CanRedo() != (branch == "redo")) {
								prepareErr = fmt.Errorf("did not prepare the requested clean history")
							}
						}
						if when == "before" {
							prepare()
							if prepareErr != nil {
								t.Fatal(prepareErr)
							}
						} else {
							f.session.App.Play().SetBeforeStop(prepare)
						}
						err := f.session.App.Handoff()
						if err == nil || !strings.Contains(err.Error(), f.owner.Path) || !called || prepareErr != nil {
							t.Fatalf("handoff missed clean structured history: handoff=%v prepare=%v called=%v", err, prepareErr, called)
						}
						if f.dirty() || !bytes.Equal(initial, f.working()) || f.owner.CanUndo() != (branch == "undo") ||
							f.owner.CanRedo() != (branch == "redo") || f.session.App.Restarting() {
							t.Fatal("refused handoff changed the clean model or its history")
						}
						owner := docs.AssetDocument(f.owner.Asset)
						if detached && owner != nil || !detached && owner != f.owner {
							t.Fatal("refused handoff changed the owner registry")
						}
						want := play.Playing
						if when == "stop" {
							want = play.Stopped
						}
						if f.session.App.Play().State() != want {
							t.Fatal("unexpected Play state after refused handoff")
						}
						f.checkSentinels(t)
						if !f.session.Step() || f.dirty() || !bytes.Equal(initial, f.working()) {
							t.Fatal("editor did not retain the clean structured model")
						}
					})
				}
			}
		}
	}
}

func TestHandoffRechecksCleanDataHistoryAfterOwnerCallback(t *testing.T) {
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
				t.Fatal("cannot close the clean asset", err)
			}
			initial := bytes.Clone(f.working())
			other, err := docs.NewTransientAsset(ids.NewAssetID(), "history-callback", "test.other", asset.ArtData, document.View|document.EditSource)
			if err != nil {
				t.Fatal(err)
			}
			called := false
			var editErr error
			other.Binding.Dirty = func() bool {
				if !called {
					called = true
					editErr = f.set(2)
					if editErr == nil {
						editErr = f.owner.Binding.Undo()
					}
				}
				return false
			}
			if err := f.session.App.Handoff(); err == nil || !strings.Contains(err.Error(), f.owner.Path) || !called || editErr != nil {
				t.Fatalf("handoff missed history from an owner callback: handoff=%v edit=%v called=%v", err, editErr, called)
			}
			if docs.AssetDocument(f.owner.Asset) != nil || docs.AssetDocument(other.Asset) != other || f.dirty() ||
				!bytes.Equal(initial, f.working()) || !f.owner.CanRedo() || f.session.App.Restarting() || f.session.App.Play().State() != play.Playing {
				t.Fatal("refused handoff changed the detached history or stopped Play")
			}
			f.checkSentinels(t)
		})
	}
}

func TestSupervisedHandoffRejectsCleanDataHistory(t *testing.T) {
	isolateHandoffTest(t)
	for _, table := range []bool{false, true} {
		name := "data"
		if table {
			name = "table"
		}
		t.Run(name, func(t *testing.T) {
			f := newHandoffStructuredFixture(t, table)
			initial := bytes.Clone(f.working())
			if err := f.set(2); err != nil {
				t.Fatal(err)
			}
			if err := f.owner.Binding.Undo(); err != nil || f.dirty() || !f.owner.CanRedo() || !bytes.Equal(initial, f.working()) {
				t.Fatal("cannot prepare clean redo history", err)
			}
			if err := session.RequestRestart(f.project.Root); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(4 * time.Second)
			for session.RestartRequested(f.project.Root) && time.Now().Before(deadline) {
				if !f.session.Step() {
					t.Fatal("supervised restart exited despite clean structured history")
				}
			}
			notice, ok := f.session.App.Context().LastNotice()
			if session.RestartRequested(f.project.Root) || !ok || notice.Level != edcontext.LevelError || !strings.Contains(i18n.EnglishOf(notice.Text), f.owner.Path) {
				t.Fatalf("failed handoff was not reported: %+v", notice)
			}
			if f.dirty() || !bytes.Equal(initial, f.working()) || !f.owner.CanRedo() || f.session.App.Restarting() || f.session.App.Play().State() != play.Playing {
				t.Fatal("supervised refusal changed the history or stopped Play")
			}
			f.checkSentinels(t)
		})
	}
}

func TestHandoffAllowsExplicitlyDiscardedDataHistory(t *testing.T) {
	isolateHandoffTest(t)
	for _, table := range []bool{false, true} {
		for _, detached := range []bool{false, true} {
			name := "data"
			if table {
				name = "table"
			}
			if detached {
				name += "/detached"
			} else {
				name += "/open"
			}
			t.Run(name, func(t *testing.T) {
				f := newHandoffStructuredFixture(t, table)
				if detached {
					if err := f.session.App.Context().Docs.CloseAsset(f.owner.Asset, false); err != nil {
						t.Fatal("cannot close the clean asset", err)
					}
				}
				initial := bytes.Clone(f.working())
				if err := f.set(2); err != nil {
					t.Fatal(err)
				}
				if err := f.owner.Binding.Undo(); err != nil || f.dirty() || !f.owner.CanRedo() || !bytes.Equal(initial, f.working()) {
					t.Fatal("cannot prepare clean redo history", err)
				}
				if err := f.session.App.Handoff(); err == nil || f.session.App.Play().State() != play.Playing {
					t.Fatal("handoff did not preserve the history before explicit discard", err)
				}
				if table {
					f.session.App.Data().RevertTable(f.owner.Asset)
				} else {
					f.session.App.Data().RevertDoc(f.owner.Asset)
				}
				f.checkSentinels(t)
				if err := f.session.App.Handoff(); err != nil || !f.session.App.Restarting() || f.session.App.Play().State() != play.Stopped {
					t.Fatal("handoff rejected an explicitly discarded history", err)
				}
			})
		}
	}
}
