package refactor

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/project"
)

func TestSourcesVerifyBeforeWriteAndRollback(t *testing.T) {
	dir := t.TempDir()
	abs := func(rel string) string { return filepath.Join(dir, rel) }
	changes := []Edit{{Path: "a", Before: []byte("a1"), After: []byte("a2")}, {Path: "b", Before: []byte("b1"), After: []byte("b2")}}
	for _, e := range changes {
		if err := os.WriteFile(abs(e.Path), e.Before, 0600); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(file, want string) {
		t.Helper()
		if b, err := os.ReadFile(abs(file)); err != nil || string(b) != want {
			t.Fatal(file, string(b), err)
		}
	}
	if err := os.WriteFile(abs("b"), []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := WriteAll(abs, changes); err == nil {
		t.Fatal("stale source accepted")
	}
	expect("a", "a1")
	expect("b", "other")
	if err := os.WriteFile(abs("b"), []byte("b1"), 0600); err != nil {
		t.Fatal(err)
	}
	full := errors.New("no space")
	_, err := publishEdits(abs, changes, func(path string, before, after []byte) error {
		if path == abs("b") {
			return full
		}
		return project.WriteChecked(path, before, after)
	})
	if !errors.Is(err, full) {
		t.Fatal(err)
	}
	expect("a", "a1")
	expect("b", "b1")
	if err := WriteAll(abs, changes); err != nil {
		t.Fatal(err)
	}
	expect("a", "a2")
	expect("b", "b2")
	if err := WriteAll(abs, Reverse(changes)); err != nil {
		t.Fatal(err)
	}
	expect("a", "a1")
	expect("b", "b1")
}
