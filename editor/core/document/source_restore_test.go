package document

import (
	"os"
	"testing"
	"time"
)

func TestRestoreSourceRevalidatesRecovery(t *testing.T) {
	m := newManager(t)
	const path = "assets/show.aesequence"
	if err := WriteAtomic(m.Abs(path), []byte("on disk")); err != nil {
		t.Fatal(err)
	}
	name := m.scriptRecoveryFile(path)
	if err := WriteAtomic(name, []byte("first draft")); err != nil {
		t.Fatal(err)
	}
	copies := m.FindScriptRecovery()
	if len(copies) != 1 {
		t.Fatal(copies)
	}
	rec := copies[0]
	other := rec
	other.Path = "assets/another.aesequence"
	if _, err := m.RestoreScriptRecovery(other); err == nil {
		t.Fatal("wrong path accepted")
	}
	changed := rec.Time.Add(2 * time.Minute)
	if err := os.Chtimes(name, changed, changed); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RestoreScriptRecovery(rec); err == nil {
		t.Fatal("stale copy accepted")
	}
	if err := WriteAtomic(name, []byte{0xff, 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RestoreScriptRecovery(m.FindScriptRecovery()[0]); err == nil {
		t.Fatal("binary accepted")
	}
	if len(m.Scripts()) != 0 {
		t.Fatal("partial restore")
	}
	if err := m.DiscardOpenRecovery(); err != nil {
		t.Fatal(err)
	}
	if pending, err := m.HasScriptRecovery(path); err != nil || !pending {
		t.Fatal("lost draft", err)
	}
}
