package state

import (
	"bytes"
	"os"
	"slices"
	"testing"
)

func TestLocalPlayerCopies(t *testing.T) {
	root := t.TempDir()
	load := func() *PlayerProfiles {
		t.Helper()
		p, err := LoadPlayerProfiles(root)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := load()
	other := load()
	raw := []byte("preferences version=1 {\n audio.volume=0.7\n}\n")
	if err := p.Add("Профиль", raw); err != nil {
		t.Fatal(err)
	}
	if other.Add("stale", raw) == nil {
		t.Fatal("created over another list")
	}
	if err := p.Add("Copy", p.Data(0)); err != nil {
		t.Fatal(err)
	}
	if p.Rename(1, "Профиль") == nil || p.Add(" \n", raw) == nil {
		t.Fatal("duplicate or bad name")
	}
	stale := load()
	if err := p.Rename(1, "Evening"); err != nil {
		t.Fatal(err)
	}
	if stale.Rename(0, "stale") == nil {
		t.Fatal("lost update")
	}
	reopened := load()
	if !slices.Equal(reopened.Names(), []string{"Профиль", "Evening"}) || !bytes.Equal(reopened.Data(1), raw) {
		t.Fatal(reopened)
	}
	if err := os.WriteFile(p.file, []byte("presets version=9 {}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPlayerProfiles(root); err == nil {
		t.Fatal("future version loaded")
	}
}
