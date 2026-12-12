package document

import (
	"bytes"
	"os"
	"testing"
	"time"
)

func TestGuardScriptCloseDecisionTracksOwnerAndBaseline(t *testing.T) {
	var missing *Manager
	if missing.GuardScriptCloseDecision(nil) != nil {
		t.Fatal("nil manager accepted a close guard")
	}
	for _, change := range []string{"none", "edit", "undo", "replacement", "reopen", "baseline", "timestamp", "validator"} {
		t.Run(change, func(t *testing.T) {
			m := newManager(t)
			const path = "scripts/private.aes"
			if err := WriteAtomic(m.Abs(path), []byte("saved\n")); err != nil {
				t.Fatal(err)
			}
			d, err := m.OpenScript(path)
			if err != nil {
				t.Fatal(err)
			}
			d.Code.ReplaceSnapshot([]byte("first edit\n"), false)
			guard := m.GuardScriptCloseDecision(d)
			if guard == nil || !guard() {
				t.Fatal("cannot capture unchanged script")
			}
			switch change {
			case "edit", "undo":
				d.Code.ReplaceSnapshot([]byte("later edit\n"), false)
				if change == "undo" && !d.Code.Undo() {
					t.Fatal("cannot create newer redo")
				}
			case "replacement":
				if err := m.DiscardScript(d); err != nil {
					t.Fatal(err)
				}
			case "reopen":
				m.CloseScript(d)
				if _, err := m.OpenScript(path); err != nil {
					t.Fatal(err)
				}
			case "baseline":
				if err := os.WriteFile(m.Abs(path), []byte("external\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				m.KeepScript(d)
			case "timestamp":
				d.DiskAt = d.DiskAt.Add(time.Second)
			case "validator":
				d.ValidateSave = func([]byte) error { return nil }
			}
			if got, want := guard(), change == "none"; got != want {
				t.Fatalf("guard after %s = %v, want %v", change, got, want)
			}
		})
	}
}

// A stale pointer must never clear a replacement journal's owned recovery.
func TestStaleScriptReloadPreservesRecovery(t *testing.T) {
	for _, operation := range []string{"discard", "reload"} {
		for _, missing := range []bool{false, true} {
			name := operation
			if missing {
				name += "/missing"
			} else {
				name += "/present"
			}
			t.Run(name, func(t *testing.T) {
				m := newManager(t)
				const path = "assets/private.meta"
				if err := WriteAtomic(m.Abs(path), []byte("saved text\n")); err != nil {
					t.Fatal(err)
				}
				old, err := m.OpenScript(path)
				if err != nil {
					t.Fatal(err)
				}
				m.CloseScript(old)
				current, err := m.OpenScript(path)
				if err != nil || current == old {
					t.Fatal("cannot open replacement journal", err)
				}
				current.Code.ReplaceSnapshot([]byte("newer work\n"), false)
				if count, err := m.writeScriptRecovery(); err != nil || count != 1 {
					t.Fatal("cannot create replacement recovery", count, err)
				}
				recovery := m.scriptRecoveryFile(path)
				before, err := os.ReadFile(recovery)
				if err != nil {
					t.Fatal(err)
				}
				if missing {
					if err := os.Remove(m.Abs(path)); err != nil {
						t.Fatal(err)
					}
				}
				if operation == "discard" {
					err = m.DiscardScript(old)
				} else {
					err = m.ReloadScript(old)
				}
				if err == nil {
					t.Error("stale script pointer was accepted")
				}
				if m.Script(path) != current || !current.Dirty() || string(current.Code.Bytes()) != "newer work\n" {
					t.Error("stale script changed replacement work")
				}
				if got, readErr := os.ReadFile(recovery); readErr != nil || !bytes.Equal(got, before) {
					t.Error("stale script changed replacement recovery", readErr)
				}
			})
		}
	}
}

func TestScriptReplacementReportsNewWorkInCallback(t *testing.T) {
	for _, operation := range []string{"discard", "reload", "discard-missing"} {
		for _, change := range []string{"edit", "reopen"} {
			t.Run(operation+"/"+change, func(t *testing.T) {
				m := newManager(t)
				const path = "scripts/private.aes"
				if err := WriteAtomic(m.Abs(path), []byte("saved\n")); err != nil {
					t.Fatal(err)
				}
				d, err := m.OpenScript(path)
				if err != nil {
					t.Fatal(err)
				}
				d.Code.ReplaceSnapshot([]byte("work to discard\n"), false)
				if operation == "discard-missing" {
					if err := os.Remove(m.Abs(path)); err != nil {
						t.Fatal(err)
					}
				}
				current, called := d, false
				var recovery []byte
				off := m.Subscribe(func(ev Event) {
					if ev.Kind != EvScriptReplaced || ev.Doc != d.ID {
						return
					}
					if called {
						t.Fatal("replacement callback repeated")
					}
					called = true
					if change == "reopen" {
						m.CloseScript(d)
						if operation == "discard-missing" {
							if err := WriteAtomic(m.Abs(path), []byte("replacement source\n")); err != nil {
								t.Fatal(err)
							}
						}
						current, err = m.OpenScript(path)
						if err != nil || current == d {
							t.Fatal("cannot reopen source", err)
						}
					}
					current.Code.ReplaceSnapshot([]byte("later work\n"), false)
					if count, err := m.writeScriptRecovery(); err != nil || count != 1 {
						t.Fatal("cannot prepare newer recovery", count, err)
					}
					recovery, err = os.ReadFile(m.scriptRecoveryFile(path))
					if err != nil {
						t.Fatal(err)
					}
				})
				defer off()
				if operation == "reload" {
					err = m.ReloadScript(d)
				} else {
					err = m.DiscardScript(d)
				}
				if err == nil || !called || m.Script(path) != current || !current.Dirty() || string(current.Code.Bytes()) != "later work\n" {
					t.Fatal("replacement did not preserve and report newer work", err)
				}
				if got, err := os.ReadFile(m.scriptRecoveryFile(path)); err != nil || !bytes.Equal(got, recovery) {
					t.Fatal("replacement changed newer owned recovery", err)
				}
			})
		}
	}
}

func TestScriptEventsReportChangedDiskBaseline(t *testing.T) {
	for _, operation := range []string{"save", "reload", "discard"} {
		t.Run(operation, func(t *testing.T) {
			m := newManager(t)
			const path = "scripts/private.aes"
			if err := WriteAtomic(m.Abs(path), []byte("saved\n")); err != nil {
				t.Fatal(err)
			}
			d, err := m.OpenScript(path)
			if err != nil {
				t.Fatal(err)
			}
			d.Code.ReplaceSnapshot([]byte("local work\n"), false)
			external := []byte("external after event\n")
			called := false
			off := m.Subscribe(func(ev Event) {
				if operation == "save" && ev.Kind != EvSourceSaved || operation != "save" && ev.Kind != EvScriptReplaced {
					return
				}
				called = true
				if err := os.WriteFile(m.Abs(path), external, 0o644); err != nil {
					t.Fatal(err)
				}
				m.KeepScript(d)
			})
			defer off()
			switch operation {
			case "save":
				err = m.SaveScript(d)
			case "reload":
				err = m.ReloadScript(d)
			case "discard":
				err = m.DiscardScript(d)
			}
			if err == nil || !called || m.Script(path) != d {
				t.Fatal("changed disk baseline was not reported", err)
			}
			if got, err := os.ReadFile(m.Abs(path)); err != nil || !bytes.Equal(got, external) {
				t.Fatal("the external write was not retained", err)
			}
		})
	}
}

// Save must report later callback edits even when its source write succeeded.
func TestScriptSaveRejectsNewWorkInSavedEvent(t *testing.T) {
	for _, branch := range []string{"edit", "undo", "reopen"} {
		t.Run(branch, func(t *testing.T) {
			m := newManager(t)
			const path = "scripts/private.aes"
			if err := WriteAtomic(m.Abs(path), []byte("saved\n")); err != nil {
				t.Fatal(err)
			}
			d, err := m.OpenScript(path)
			if err != nil {
				t.Fatal(err)
			}
			d.Code.ReplaceSnapshot([]byte("requested save\n"), false)
			current := d
			var recovery []byte
			called := false
			off := m.Subscribe(func(ev Event) {
				if ev.Kind != EvSourceSaved || ev.Doc != d.ID {
					return
				}
				if called {
					t.Fatal("save callback repeated")
				}
				called = true
				if branch == "reopen" {
					m.CloseScript(d)
					current, err = m.OpenScript(path)
					if err != nil || current == d {
						t.Fatal("cannot reopen source", err)
					}
				}
				current.Code.ReplaceSnapshot([]byte("later work\n"), false)
				if branch == "undo" && !current.Code.Undo() {
					t.Fatal("cannot prepare hidden redo")
				}
				if branch != "undo" {
					if count, err := m.writeScriptRecovery(); err != nil || count != 1 {
						t.Fatal("cannot prepare newer recovery", count, err)
					}
					recovery, err = os.ReadFile(m.scriptRecoveryFile(path))
					if err != nil {
						t.Fatal(err)
					}
				}
			})
			defer off()
			if err := m.SaveScript(d); err == nil {
				t.Error("Save reported success after newer work in its callback")
			}
			if !called || m.Script(path) != current {
				t.Fatal("callback did not retain the current owner")
			}
			if branch == "undo" {
				if !current.Code.CanRedo() || string(current.Code.Bytes()) != "requested save\n" {
					t.Error("newer Redo was lost")
				}
			} else if !current.Dirty() || string(current.Code.Bytes()) != "later work\n" {
				t.Error("newer working text was lost")
			} else if got, err := os.ReadFile(m.scriptRecoveryFile(path)); err != nil || !bytes.Equal(got, recovery) {
				t.Error("newer owned recovery changed", err)
			}
			if got, err := os.ReadFile(m.Abs(path)); err != nil || string(got) != "requested save\n" {
				t.Error("requested file write was not retained", err)
			}
		})
	}
}
