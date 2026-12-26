package shell

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/updateui"
)

// The callback and all source and recovery files belong to a temporary project.
func TestShellSaveAllRejectsLaterDocument(t *testing.T) {
	for _, late := range []string{"edit", "disk-baseline"} {
		t.Run(late, func(t *testing.T) {
			root := t.TempDir()
			docs := document.NewManager(document.Options{Root: root})
			const first, second = "scripts/first.aes", "scripts/second.aes"
			for _, name := range []string{first, second} {
				if err := document.WriteAtomic(docs.Abs(name), []byte("before\n")); err != nil {
					t.Fatal(err)
				}
			}
			a, err := docs.OpenScript(first)
			if err != nil {
				t.Fatal(err)
			}
			b, err := docs.OpenScript(second)
			if err != nil {
				t.Fatal(err)
			}
			a.Code.ReplaceSnapshot([]byte("requested first\n"), false)
			b.Code.ReplaceSnapshot([]byte("requested second\n"), false)
			called := false
			var wantedRecovery []byte
			recovery := filepath.Join(root, filepath.FromSlash(document.RecoveryDir), hex.EncodeToString([]byte(second))+document.ScriptExt)
			wantDisk, wantWorking := []byte("before\n"), []byte("requested second\n")
			off := docs.Subscribe(func(ev document.Event) {
				if called || ev.Kind != document.EvSourceSaved || ev.Doc != a.ID {
					return
				}
				called = true
				if late == "edit" {
					wantWorking = []byte("newer second\n")
					b.Code.ReplaceSnapshot(wantWorking, false)
				} else {
					wantDisk = []byte("external second\n")
					if err := os.WriteFile(docs.Abs(second), wantDisk, 0o644); err != nil {
						t.Fatal(err)
					}
					docs.KeepScript(b)
				}
				if count, err := docs.WriteRecovery(); err != nil || count != 1 {
					t.Fatal("cannot prepare later owned recovery", count, err)
				}
				wantedRecovery, err = os.ReadFile(recovery)
				if err != nil {
					t.Fatal(err)
				}
			})
			defer off()
			editor := &App{ctx: &context.Editor{Docs: docs}}
			if err := editor.saveAll(); err == nil || !called {
				t.Fatal("shell Save All accepted a later document generation", err)
			}
			if docs.Script(second) != b || !b.Dirty() || !bytes.Equal(b.Code.Bytes(), wantWorking) {
				t.Fatal("shell Save All acknowledged or lost later work")
			}
			if got, err := os.ReadFile(recovery); err != nil || !bytes.Equal(got, wantedRecovery) {
				t.Fatal("shell Save All lost later owned recovery", err)
			}
			if got, err := os.ReadFile(docs.Abs(second)); err != nil || !bytes.Equal(got, wantDisk) {
				t.Fatal("shell Save All published an unauthorized later document", err)
			}
			if got, err := os.ReadFile(docs.Abs(first)); err != nil || string(got) != "requested first\n" {
				t.Fatal("completed first write was not retained", err)
			}
		})
	}
}

func TestShellSaveAllReportsPendingDecision(t *testing.T) {
	docs := document.NewManager(document.Options{Root: t.TempDir()})
	d, err := docs.NewTransientAsset(ids.NewAssetID(), "drawing", "art", asset.ArtTexture, document.View|document.EditSource)
	if err != nil {
		t.Fatal(err)
	}
	d.Binding.Dirty = func() bool { return true }
	d.Binding.Save = func() error { return document.ErrSavePending }
	editor := &App{ctx: &context.Editor{Docs: docs}}
	if err := editor.saveAll(); !errors.Is(err, document.ErrSavePending) || docs.AssetDocument(d.Asset) != d {
		t.Fatal("pending Save All was treated as completed", err)
	}
}

type pendingSaveUpdater struct {
	updateui.Host
	installs, restores int
}

func (u *pendingSaveUpdater) Install() (bool, error) { u.installs++; return false, nil }
func (u *pendingSaveUpdater) Restore() (bool, error) { u.restores++; return false, nil }

func TestPendingSaveAllDoesNotStartProjectSwitchOrUpdate(t *testing.T) {
	for _, route := range []string{"project", "install", "restore"} {
		t.Run(route, func(t *testing.T) {
			t.Setenv("SDL_AUDIO_DRIVER", "dummy")
			t.Setenv("SDL_AUDIODRIVER", "dummy")
			docs := document.NewManager(document.Options{Root: t.TempDir()})
			d, err := docs.NewTransientAsset(ids.NewAssetID(), "drawing", "art", asset.ArtTexture, document.View|document.EditSource)
			if err != nil {
				t.Fatal(err)
			}
			d.Binding.Dirty = func() bool { return true }
			d.Binding.Save = func() error { return document.ErrSavePending }
			updates, relaunches := &pendingSaveUpdater{}, 0
			a := exampleDropApp(t, &context.Editor{Docs: docs}, Options{
				Updates: updates, Relaunch: func(string, string) error { relaunches++; return nil },
			})
			switch route {
			case "project":
				if err := a.switchTo("/private-synthetic-project", ""); err != nil {
					t.Fatal(err)
				}
			case "install":
				a.restartForUpdate(true)
			case "restore":
				a.restartForUpdate(false)
			}
			questions := a.ctx.TakeQuestions()
			if len(questions) != 1 || questions[0].Then == nil {
				t.Fatal("missing unsaved-changes decision")
			}
			questions[0].Then(0)
			if a.quitting || relaunches != 0 || updates.installs != 0 || updates.restores != 0 || docs.AssetDocument(d.Asset) != d {
				t.Fatal("pending Save All started a project switch or update")
			}
		})
	}
}
