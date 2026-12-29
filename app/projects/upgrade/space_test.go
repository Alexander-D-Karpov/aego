//go:build !js

package upgrade

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpaceBeforeBackup(t *testing.T) {
	src, _, pl := setup(t)
	checkSpaceBeforeBackup(t, src, pl)
	if err := requireSpace(src, 8, func(string) (uint64, error) { return 8, nil }); err != nil {
		t.Fatal(err)
	}
	if err := requireSpace(src, 1, func(string) (uint64, error) { return 0, os.ErrPermission }); !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
}

func checkSpaceBeforeBackup(t *testing.T, src string, pl *Plan) {
	t.Helper()
	ctx := t.Context()
	parent := t.TempDir()
	dest := filepath.Join(parent, "archive")
	var checked string
	err := backup(ctx, src, dest, pl.ID, func(dir string) (uint64, error) {
		checked = dir
		return uint64(pl.BackupBytes), nil
	})
	if checked != parent || err == nil || !strings.Contains(err.Error(), "not enough space") {
		t.Fatalf("space check for %q: %v", checked, err)
	}
	if files, err := os.ReadDir(parent); err != nil || len(files) != 0 {
		t.Fatal("partial backup", files, err)
	}
	if err := verifyInputs(ctx, src, pl, false); err != nil {
		t.Fatal(err)
	}
}
