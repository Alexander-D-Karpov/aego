package document

import (
	"bytes"
	"os"
	"testing"
)

// A later journal edit must be reported without rolling back the completed write.
func TestScriptSavePreservesLaterCallbackWork(t *testing.T) {
	for _, stage := range []string{"validation", "before-write", "after-write", "after-write-undo", "reopen-after-write"} {
		t.Run(stage, func(t *testing.T) {
			m := newManager(t)
			const path = "scripts/private.aes"
			before, requested, newer := []byte("before\n"), []byte("requested save\n"), []byte("newer callback work\n")
			if err := WriteAtomic(m.Abs(path), before); err != nil {
				t.Fatal(err)
			}
			d, err := m.OpenScript(path)
			if err != nil {
				t.Fatal(err)
			}
			d.Code.ReplaceSnapshot(requested, false)
			if count, err := m.writeScriptRecovery(); err != nil || count != 1 {
				t.Fatal("cannot create initial synthetic recovery", count, err)
			}
			called := false
			var active *ScriptDocument
			var recovery []byte
			introduce := func() {
				called = true
				active = d
				if stage == "reopen-after-write" {
					m.CloseScript(d)
					var err error
					active, err = m.OpenScript(path)
					if err != nil || active == d {
						t.Fatal("cannot reopen synthetic document", err)
					}
				}
				active.Code.ReplaceSnapshot(newer, false)
				if stage == "after-write-undo" && (!active.Code.Undo() || !active.Code.CanRedo()) {
					t.Fatal("cannot prepare newer hidden Redo")
				}
				if count, err := m.writeScriptRecovery(); err != nil || count != 1 {
					t.Fatal("cannot write newer synthetic recovery", count, err)
				}
				var err error
				recovery, err = os.ReadFile(m.scriptRecoveryFile(path))
				if err != nil {
					t.Fatal(err)
				}
			}
			if stage == "validation" {
				d.ValidateSave = func(data []byte) error {
					if !bytes.Equal(data, requested) {
						t.Fatal("validation received unexpected bytes")
					}
					introduce()
					return nil
				}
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
			if err := m.SaveScript(d); err == nil || !called {
				t.Fatal("save accepted newer callback work or callback did not run", err)
			}
			wantWorking := newer
			if stage == "after-write-undo" {
				wantWorking = requested
			}
			if m.Script(path) != active || !active.Dirty() || !bytes.Equal(active.Code.Bytes(), wantWorking) ||
				stage == "after-write-undo" && !active.Code.CanRedo() {
				t.Fatal("save acknowledged or lost newer callback work")
			}
			if got, err := os.ReadFile(m.scriptRecoveryFile(path)); err != nil || !bytes.Equal(got, recovery) {
				t.Fatal("save discarded newer callback recovery", err)
			}
			wantDisk := requested
			if stage == "validation" || stage == "before-write" {
				wantDisk = before
			}
			if got, err := os.ReadFile(m.Abs(path)); err != nil || !bytes.Equal(got, wantDisk) {
				t.Fatal("save wrote unexpected source postimage", err)
			}
		})
	}
}

func TestScriptSaveProtectsValidatedImageAndHostCompletion(t *testing.T) {
	for _, stage := range []string{"normal", "validation-copy", "no-write", "duplicate-write"} {
		t.Run(stage, func(t *testing.T) {
			m := newManager(t)
			const path = "scripts/private.aes"
			before, requested := []byte("before\n"), []byte("requested save\n")
			if err := WriteAtomic(m.Abs(path), before); err != nil {
				t.Fatal(err)
			}
			d, err := m.OpenScript(path)
			if err != nil {
				t.Fatal(err)
			}
			d.Code.ReplaceSnapshot(requested, false)
			if count, err := m.writeScriptRecovery(); err != nil || count != 1 {
				t.Fatal("cannot create synthetic recovery", count, err)
			}
			switch stage {
			case "validation-copy":
				d.ValidateSave = func(data []byte) error {
					data[0] = 'X'
					return nil
				}
			case "no-write":
				m.opt.SourceWrite = func(func() error) error { return nil }
			case "duplicate-write":
				m.opt.SourceWrite = func(write func() error) error {
					if err := write(); err != nil {
						return err
					}
					_ = write() // A broken host ignores the second callback's error.
					return nil
				}
			}
			err = m.SaveScript(d)
			success := stage == "normal" || stage == "validation-copy"
			if (err == nil) != success {
				t.Fatal("unexpected Save result", err)
			}
			wantDisk := requested
			if stage == "no-write" {
				wantDisk = before
			}
			if got, err := os.ReadFile(m.Abs(path)); err != nil || !bytes.Equal(got, wantDisk) {
				t.Fatal("unexpected saved image", err)
			}
			_, recoveryErr := os.ReadFile(m.scriptRecoveryFile(path))
			if success {
				if d.Dirty() || !os.IsNotExist(recoveryErr) || !d.Code.Undo() || !d.Dirty() {
					t.Fatal("ordinary Save lost its checkpoint, history or recovery cleanup", recoveryErr)
				}
			} else if !d.Dirty() || recoveryErr != nil {
				t.Fatal("incomplete host Save acknowledged work or lost recovery", recoveryErr)
			}
		})
	}
}

func TestScriptSaveRetainsLateHiddenVolatileHistory(t *testing.T) {
	m := newManager(t)
	const path = "scripts/private.aes"
	if err := WriteAtomic(m.Abs(path), []byte("before\n")); err != nil {
		t.Fatal(err)
	}
	d, err := m.OpenScript(path)
	if err != nil {
		t.Fatal(err)
	}
	requested := []byte("requested save\n")
	d.Code.ReplaceSnapshot(requested, false)
	if count, err := m.writeScriptRecovery(); err != nil || count != 1 {
		t.Fatal("cannot create synthetic recovery", count, err)
	}
	recovery, err := os.ReadFile(m.scriptRecoveryFile(path))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Code.AttachVolatile(); err != nil {
		t.Fatal(err)
	}
	m.opt.SourceWrite = func(write func() error) error {
		if err := write(); err != nil {
			return err
		}
		if changed, err := d.Code.ReplaceVolatile(d.Code.Rev(), []byte("private state")); err != nil || !changed || !d.Code.Undo() {
			t.Fatal("cannot prepare late hidden structured Redo", err)
		}
		return nil
	}
	if err := m.SaveScript(d); err == nil || !d.Code.HasVolatileHistory() || !d.Code.CanRedo() || !d.Dirty() {
		t.Fatal("save acknowledged or lost late hidden structured history", err)
	}
	if got, err := os.ReadFile(m.scriptRecoveryFile(path)); err != nil || !bytes.Equal(got, recovery) {
		t.Fatal("save removed prior owned recovery", err)
	}
	if got, err := os.ReadFile(m.Abs(path)); err != nil || !bytes.Equal(got, requested) {
		t.Fatal("unexpected authorized source postimage", err)
	}
}
