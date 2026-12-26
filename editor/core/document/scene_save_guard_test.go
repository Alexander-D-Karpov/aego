package document

import (
	"bytes"
	"os"
	"testing"

	"go.akarpov.ru/aego/editor/core/history"
	"go.akarpov.ru/aego/scene"
)

// All callbacks and recoveries here belong to synthetic temporary scenes.
func TestSceneSavePreservesLaterCallbackWork(t *testing.T) {
	for _, stage := range []string{"before-write", "after-write", "checkpoint"} {
		t.Run(stage, func(t *testing.T) {
			m := newManager(t)
			d := m.New("scenes/private.aescene", sampleScene(m, 1))
			if err := m.Save(d.ID); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(m.Abs(d.Path))
			if err != nil {
				t.Fatal(err)
			}
			d.Scene().Create(d.Scene().Root(), "requested")
			d.Scene().Flush()
			d.MarkDirty()
			requested := m.Snapshot(d)
			if count, err := m.WriteRecovery(); err != nil || count != 1 {
				t.Fatal("cannot write initial recovery", count, err)
			}
			called := false
			var recovery, newer []byte
			introduce := func() {
				if called {
					return
				}
				called = true
				d.Scene().Create(d.Scene().Root(), "later")
				d.Scene().Flush()
				d.MarkDirty()
				newer = m.Snapshot(d)
				if count, err := m.WriteRecovery(); err != nil || count != 1 {
					t.Fatal("cannot write later recovery", count, err)
				}
				var err error
				recovery, err = os.ReadFile(m.recoveryFile(d.Path))
				if err != nil {
					t.Fatal(err)
				}
			}
			if stage == "checkpoint" {
				off := d.History.Subscribe(introduce)
				defer off()
			} else {
				m.opt.SourceWrite = func(write func() error) error {
					if stage == "before-write" {
						introduce()
						return write()
					}
					if err := write(); err != nil {
						return err
					}
					introduce()
					return nil
				}
			}
			if err := m.Save(d.ID); err == nil || !called {
				t.Fatal("scene Save accepted later callback work", err)
			}
			if m.Get(d.ID) != d || !d.Dirty() || !bytes.Equal(m.Snapshot(d), newer) {
				t.Fatal("scene Save acknowledged or lost later work")
			}
			if got, err := os.ReadFile(m.recoveryFile(d.Path)); err != nil || !bytes.Equal(got, recovery) {
				t.Fatal("scene Save removed later owned recovery", err)
			}
			wantDisk := requested
			if stage == "before-write" {
				wantDisk = before
			}
			if got, err := os.ReadFile(m.Abs(d.Path)); err != nil || !bytes.Equal(got, wantDisk) {
				t.Fatal("scene Save wrote unexpected postimage", err)
			}
		})
	}
}

func TestSceneSaveAllRejectsLaterSceneWork(t *testing.T) {
	for _, initiallyDirty := range []bool{false, true} {
		name := "later-clean"
		if initiallyDirty {
			name = "later-dirty"
		}
		t.Run(name, func(t *testing.T) {
			m := newManager(t)
			first := m.New("scenes/first.aescene", sampleScene(m, 1))
			second := m.New("scenes/second.aescene", sampleScene(m, 2))
			if err := m.Save(first.ID); err != nil {
				t.Fatal(err)
			}
			if err := m.Save(second.ID); err != nil {
				t.Fatal(err)
			}
			first.Scene().Create(first.Scene().Root(), "requested-first")
			first.Scene().Flush()
			first.MarkDirty()
			requested := m.Snapshot(first)
			if initiallyDirty {
				second.Scene().Create(second.Scene().Root(), "requested-second")
				second.Scene().Flush()
				second.MarkDirty()
			}
			secondBefore, err := os.ReadFile(m.Abs(second.Path))
			if err != nil {
				t.Fatal(err)
			}
			called := false
			var recovery, newer []byte
			off := m.Subscribe(func(e Event) {
				if called || e.Kind != EvSaved || e.Doc != first.ID {
					return
				}
				called = true
				second.Scene().Create(second.Scene().Root(), "later-second")
				second.Scene().Flush()
				second.MarkDirty()
				newer = m.Snapshot(second)
				if count, err := m.WriteRecovery(); err != nil || count != 1 {
					t.Fatal("cannot write later scene recovery", count, err)
				}
				var err error
				recovery, err = os.ReadFile(m.recoveryFile(second.Path))
				if err != nil {
					t.Fatal(err)
				}
			})
			defer off()
			if err := m.SaveAll(); err == nil || !called {
				t.Fatal("Save All accepted later scene work", err)
			}
			if !second.Dirty() || !bytes.Equal(m.Snapshot(second), newer) {
				t.Fatal("Save All acknowledged or lost later scene work")
			}
			if got, err := os.ReadFile(m.recoveryFile(second.Path)); err != nil || !bytes.Equal(got, recovery) {
				t.Fatal("Save All removed later scene recovery", err)
			}
			if got, err := os.ReadFile(m.Abs(first.Path)); err != nil || !bytes.Equal(got, requested) {
				t.Fatal("authorized first scene postimage differs", err)
			}
			if got, err := os.ReadFile(m.Abs(second.Path)); err != nil || !bytes.Equal(got, secondBefore) {
				t.Fatal("Save All published later scene work", err)
			}
		})
	}
}

func TestSaveAllWithSceneGuardsOtherDocuments(t *testing.T) {
	for _, late := range []bool{false, true} {
		name := "current"
		if late {
			name = "later-scene"
		}
		t.Run(name, func(t *testing.T) {
			m := newManager(t)
			first := m.New("scenes/first.aescene", sampleScene(m, 1))
			second := m.New("scenes/second.aescene", sampleScene(m, 2))
			if err := m.Save(first.ID); err != nil {
				t.Fatal(err)
			}
			if err := m.Save(second.ID); err != nil {
				t.Fatal(err)
			}
			first.Scene().Create(first.Scene().Root(), "requested-first")
			first.Scene().Flush()
			first.MarkDirty()
			second.Scene().Create(second.Scene().Root(), "requested-second")
			second.Scene().Flush()
			second.MarkDirty()
			original, err := os.ReadFile(m.Abs(second.Path))
			if err != nil {
				t.Fatal(err)
			}
			var calls []ID
			err = m.SaveAllWithScene(func(d *SceneDocument) error {
				calls = append(calls, d.ID)
				if err := m.Save(d.ID); err != nil {
					return err
				}
				if late && d == first {
					second.Scene().Create(second.Scene().Root(), "later-second")
					second.Scene().Flush()
					second.MarkDirty()
				}
				return nil
			})
			if late {
				if err == nil || len(calls) != 1 || calls[0] != first.ID || !second.Dirty() {
					t.Fatal("Save All hook accepted later scene work", err, calls)
				}
				if got, err := os.ReadFile(m.Abs(second.Path)); err != nil || !bytes.Equal(got, original) {
					t.Fatal("Save All hook published the later scene", err)
				}
			} else if err != nil || len(calls) != 2 || first.Dirty() || second.Dirty() {
				t.Fatal("current Save All did not call the scene hook", err, calls)
			}
		})
	}
}

func TestSceneSaveAllWritesExistingScenes(t *testing.T) {
	m := newManager(t)
	for _, name := range []string{"first", "second"} {
		d := m.New("scenes/"+name+".aescene", sampleScene(m, 1))
		if err := m.Save(d.ID); err != nil {
			t.Fatal(err)
		}
		d.Scene().Create(d.Scene().Root(), "requested")
		d.Scene().Flush()
		d.MarkDirty()
	}
	if count, err := m.WriteRecovery(); err != nil || count != 2 {
		t.Fatal("cannot write initial recoveries", count, err)
	}
	if err := m.SaveAll(); err != nil {
		t.Fatal(err)
	}
	for _, d := range m.Docs() {
		if d.Dirty() {
			t.Fatal("existing scene remained dirty")
		}
		if got, err := os.ReadFile(m.Abs(d.Path)); err != nil || !bytes.Equal(got, m.Snapshot(d)) {
			t.Fatal("existing scene was not saved", err)
		}
		if _, err := os.Stat(m.recoveryFile(d.Path)); !os.IsNotExist(err) {
			t.Fatal("saved scene retained owned recovery", err)
		}
	}
}

func TestSceneSaveAllDetectsUntrackedLaterField(t *testing.T) {
	for _, dirty := range []bool{false, true} {
		name := "clean"
		if dirty {
			name = "dirty"
		}
		t.Run(name, func(t *testing.T) {
			m := newManager(t)
			first := m.New("scenes/first.aescene", sampleScene(m, 1))
			second := m.New("scenes/second.aescene", sampleScene(m, 2))
			if err := m.Save(first.ID); err != nil {
				t.Fatal(err)
			}
			if err := m.Save(second.ID); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(m.Abs(second.Path))
			if err != nil {
				t.Fatal(err)
			}
			first.Scene().Create(first.Scene().Root(), "requested")
			first.Scene().Flush()
			first.MarkDirty()
			if dirty {
				second.Scene().Create(second.Scene().Root(), "requested")
				second.Scene().Flush()
				second.MarkDirty()
			}
			called := false
			var newer []byte
			off := m.Subscribe(func(e Event) {
				if called || e.Kind != EvSaved || e.Doc != first.ID {
					return
				}
				called = true
				h, ok := scene.Get[Health](second.Scene(), second.Scene().Find(second.Scene().Root(), "A"))
				if !ok {
					t.Fatal("missing synthetic component")
				}
				h.Max = 9 // An owner callback bypasses History and Scene revision.
				newer = m.Snapshot(second)
			})
			defer off()
			if err := m.SaveAll(); err == nil || !called {
				t.Fatal("Save All accepted the later component", err)
			}
			if !second.Dirty() || !bytes.Equal(m.Snapshot(second), newer) {
				t.Fatal("later component was lost or not marked dirty")
			}
			if got, err := os.ReadFile(m.Abs(second.Path)); err != nil || !bytes.Equal(got, before) {
				t.Fatal("Save All published the later component", err)
			}
		})
	}
}

func TestSceneSaveProtectsSnapshotAndHistory(t *testing.T) {
	for _, stage := range []string{"direct-field", "hidden-redo", "saved-event", "reopen"} {
		t.Run(stage, func(t *testing.T) {
			m := newManager(t)
			d := m.New("scenes/private.aescene", sampleScene(m, 1))
			if err := m.Save(d.ID); err != nil {
				t.Fatal(err)
			}
			node := d.Scene().ID(d.Scene().Find(d.Scene().Root(), "A"))
			if err := d.Props.Rename(nil, node, "requested"); err != nil {
				t.Fatal(err)
			}
			requested := m.Snapshot(d)
			if count, err := m.WriteRecovery(); err != nil || count != 1 {
				t.Fatal("cannot write initial recovery", count, err)
			}
			called := false
			active := d
			var recovery, newer []byte
			introduce := func() {
				if called {
					return
				}
				called = true
				if stage == "reopen" {
					if err := m.Close(d.ID, true); err != nil {
						t.Fatal(err)
					}
					var err error
					active, err = m.Open(d.Path)
					if err != nil || active == d {
						t.Fatal("cannot reopen the scene", err)
					}
				}
				switch stage {
				case "direct-field":
					h, ok := scene.Get[Health](active.Scene(), active.Scene().Find(active.Scene().Root(), "requested"))
					if !ok {
						t.Fatal("missing synthetic component")
					}
					h.Max = 9 // No History notification or Scene revision.
				case "hidden-redo":
					if err := active.Props.Rename(nil, node, "later"); err != nil {
						t.Fatal(err)
					}
					if err := active.History.Undo(); err != nil || !active.History.CanRedo() {
						t.Fatal("cannot prepare hidden Redo", err)
					}
				default:
					active.Scene().Create(active.Scene().Root(), "later")
					active.Scene().Flush()
					active.MarkDirty()
				}
				newer = m.Snapshot(active)
				if count, err := m.WriteRecovery(); err != nil || count != 1 {
					t.Fatal("cannot write newer recovery", count, err)
				}
				var err error
				recovery, err = os.ReadFile(m.recoveryFile(active.Path))
				if err != nil {
					t.Fatal(err)
				}
			}
			if stage == "saved-event" {
				off := m.Subscribe(func(e Event) {
					if e.Kind == EvSaved && e.Doc == d.ID {
						introduce()
					}
				})
				defer off()
			} else {
				m.opt.SourceWrite = func(write func() error) error {
					if err := write(); err != nil {
						return err
					}
					introduce()
					return nil
				}
			}
			if err := m.Save(d.ID); err == nil || !called {
				t.Fatal("scene Save accepted later state", err)
			}
			if m.Find(active.Path) != active || !active.Dirty() || !bytes.Equal(m.Snapshot(active), newer) ||
				stage == "hidden-redo" && !active.History.CanRedo() {
				t.Fatal("scene Save acknowledged or lost later state")
			}
			if got, err := os.ReadFile(m.recoveryFile(active.Path)); err != nil || !bytes.Equal(got, recovery) {
				t.Fatal("scene Save removed newer recovery", err)
			}
			if got, err := os.ReadFile(m.Abs(active.Path)); err != nil || !bytes.Equal(got, requested) {
				t.Fatal("authorized scene postimage differs", err)
			}
		})
	}
}

func TestSceneSaveRejectsIncompleteHostAndOpenTransaction(t *testing.T) {
	for _, stage := range []string{"no-write", "duplicate-write", "transaction"} {
		t.Run(stage, func(t *testing.T) {
			m := newManager(t)
			d := m.New("scenes/private.aescene", sampleScene(m, 1))
			if err := m.Save(d.ID); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(m.Abs(d.Path))
			if err != nil {
				t.Fatal(err)
			}
			d.Scene().Create(d.Scene().Root(), "requested")
			d.Scene().Flush()
			d.MarkDirty()
			requested := m.Snapshot(d)
			if count, err := m.WriteRecovery(); err != nil || count != 1 {
				t.Fatal("cannot write initial recovery", count, err)
			}
			recovery, err := os.ReadFile(m.recoveryFile(d.Path))
			if err != nil {
				t.Fatal(err)
			}
			switch stage {
			case "no-write":
				m.opt.SourceWrite = func(func() error) error { return nil }
			case "duplicate-write":
				m.opt.SourceWrite = func(write func() error) error {
					if err := write(); err != nil {
						return err
					}
					_ = write() // Deliberately ignore the broken host's second call.
					return nil
				}
			case "transaction":
				tx := d.History.Begin("unfinished")
				defer tx.Abort()
			}
			if err := m.Save(d.ID); err == nil || !d.Dirty() {
				t.Fatal("scene Save acknowledged an incomplete operation", err)
			}
			if got, err := os.ReadFile(m.recoveryFile(d.Path)); err != nil || !bytes.Equal(got, recovery) {
				t.Fatal("scene Save removed recovery", err)
			}
			want := before
			if stage == "duplicate-write" {
				want = requested
			}
			if got, err := os.ReadFile(m.Abs(d.Path)); err != nil || !bytes.Equal(got, want) {
				t.Fatal("scene Save wrote an unexpected image", err)
			}
		})
	}
}

type sceneHistoryOnly struct{}

func (sceneHistoryOnly) Label() string              { return "private history" }
func (sceneHistoryOnly) Do(history.Target) error    { return nil }
func (sceneHistoryOnly) Undo(history.Target) error  { return nil }
func (sceneHistoryOnly) Merge(history.Command) bool { return false }

func TestSceneSaveProtectsCheckpointRedo(t *testing.T) {
	m := newManager(t)
	d := m.New("scenes/private.aescene", sampleScene(m, 1))
	if err := m.Save(d.ID); err != nil {
		t.Fatal(err)
	}
	d.MarkDirty()
	called := false
	off := d.History.Subscribe(func() {
		if called {
			return
		}
		called = true
		if err := d.History.Exec(sceneHistoryOnly{}); err != nil {
			t.Fatal(err)
		}
		if err := d.History.Undo(); err != nil || !d.History.CanRedo() {
			t.Fatal("cannot prepare late hidden Redo", err)
		}
	})
	defer off()
	if err := m.Save(d.ID); err == nil || !called || !d.History.CanRedo() || !d.Dirty() {
		t.Fatal("Save accepted or lost late hidden Redo", err)
	}
}
