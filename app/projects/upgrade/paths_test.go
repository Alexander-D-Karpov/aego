//go:build aego_export_smoke && !js

package upgrade

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/vfs/osfs"
)

func TestArchivedPaths(t *testing.T) {
	for _, h := range history {
		t.Run(h.version, func(t *testing.T) {
			src := h.extract(t)
			if h.version != "0.13" {
				useLegacyInput(t, src)
			}
			checkArchivePaths(t, h, src)
		})
	}
}

func checkArchivePaths(t *testing.T, h historicProject, src string) {
	t.Helper()
	ctx := t.Context()
	before := review(t, src)
	refuse := func(action, problem string) {
		t.Helper()
		dest := filepath.Join(t.TempDir(), "sibling")
		err := Backup(ctx, src, dest, before.ID)
		if err == nil || !strings.Contains(err.Error(), problem) {
			t.Fatalf("%s: %v", action, err)
		}
		if _, err := os.Lstat(dest); !os.IsNotExist(err) {
			t.Fatal("partial backup", err)
		}
		t.Logf("upgrade %s/%s checked", h.version, action)
	}
	tests := filepath.Join(src, "tests")
	name := filepath.Join(tests, "Notes.txt")
	file(t, name, "draft")
	other := filepath.Join(tests, "notes.txt")
	if _, err := os.Stat(other); os.IsNotExist(err) {
		file(t, other, "other")
		refuse("case", "ambiguous")
		if sourceText(t, tests, "Notes.txt") != "draft" || sourceText(t, tests, "notes.txt") != "other" {
			t.Fatal("case conflict overwrote a file")
		}
		if err := os.Remove(other); err != nil {
			t.Fatal(err)
		}
	} else {
		f, err := os.OpenFile(other, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			f.Close()
			t.Fatal("alias created")
		}
		if !errors.Is(err, os.ErrExist) || sourceText(t, tests, "Notes.txt") != "draft" {
			t.Fatal(err)
		}
		t.Logf("upgrade %s/case checked", h.version)
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	file(t, filepath.Join(outside, "private.txt"), "private")
	if err := os.Symlink(outside, name); err != nil {
		t.Fatal(err)
	}
	refuse("symlink", "unsupported project entry")
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if sourceText(t, outside, "private.txt") != "private" {
		t.Fatal("outside file changed")
	}
	deep := filepath.Join(tests, strings.Repeat("d/", 129), "file.txt")
	file(t, deep, "keep")
	refuse("long", "excessive")
	if err := os.RemoveAll(filepath.Join(tests, "d")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(src, project.FileName)
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := osfs.LockExclusive(f); err != nil {
		t.Fatal(err)
	}
	refuse("locked", "locked")
	osfs.Unlock(f)
	assertFiles(t, src, before, false)
	if err := os.Chmod(path, 0444); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0600)
	ro := review(t, src)
	dest := filepath.Join(t.TempDir(), "backup")
	if err := Backup(ctx, src, dest, ro.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, src, dest, ro.ID, false); !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	if err := project.CheckUpgrade(src); err != nil {
		t.Fatal(err)
	}
	assertFiles(t, src, ro, false)
	t.Logf("upgrade %s/read-only checked", h.version)
}
