//go:build !js

package content

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
)

func TestCacheRespectsReadersAndSelections(t *testing.T) {
	ctx, store := t.Context(), t.TempDir()
	first := initial(t, store)
	revision := filepath.Join(store, first.Revision)
	_, files, err := player.Mount(revision)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := files.Open("data://" + first.data.Packages[0].Paths[0])
	if err != nil {
		t.Fatal(err)
	}
	files.Unmount(bundle.Scheme)
	defer stream.Close()
	blocked := func(id string, why string) {
		t.Helper()
		if err := RemoveCached(ctx, store, id); err == nil {
			t.Fatal("removed", why)
		}
		result, err := Cache(ctx, store)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range result.Entries {
			if entry.Name == id && entry.Keep == why {
				return
			}
		}
		t.Fatal(why, result)
	}
	blocked(first.Revision, "current")
	for _, v := range []byte{2, 3} {
		dir, c := fixture(t, v, false)
		if _, err := Stage(ctx, dir, store, c.Revision, DefaultQuota); err != nil {
			t.Fatal(err)
		}
		blocked(c.Revision, "trial")
		if _, err := Select(ctx, store, c.Revision, false); err != nil {
			t.Fatal(err)
		}
		if v == 2 {
			blocked(first.Revision, "previous")
		}
	}
	blocked(first.Revision, "busy")
	if data, err := io.ReadAll(stream); err != nil || len(data) == 0 {
		t.Fatal("reader after unmount", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Pin(ctx, store, first.Revision, true); err != nil {
		t.Fatal(err)
	}
	blocked(first.Revision, "pinned")
	if err := Pin(ctx, store, first.Revision, false); err != nil {
		t.Fatal(err)
	}
	before, err := Cache(ctx, store)
	if err != nil || before.Removable != first.Bytes {
		t.Fatal(before, err)
	}
	if err := RemoveCached(ctx, store, first.Revision); err != nil {
		t.Fatal(err)
	}
	after, err := Cache(ctx, store)
	if err != nil || after.Bytes != before.Bytes-first.Bytes || after.Removable != 0 || after.Selection != before.Selection {
		t.Fatal(after, err)
	}
	for _, id := range []string{after.Current, after.Previous} {
		if _, err := checked(ctx, store, id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRetiredPackagesRequireSameManifestAndNoReaders(t *testing.T) {
	store := t.TempDir()
	catalog := initial(t, store)
	path := filepath.Join(store, catalog.Revision)
	dir, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	files, err := ownedArchives(dir)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := exclusiveManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := manifest.Stat()
	manifest.Close()
	if err != nil {
		t.Fatal(err)
	}
	_, v, err := player.Mount(path)
	if err != nil {
		t.Fatal(err)
	}
	err = removeRetired(dir, identity, files)
	v.Unmount(bundle.Scheme)
	if err == nil {
		t.Fatal("deleted archives while mounted")
	}
	if err := dir.Rename(bundle.ManifestFile, "original"); err != nil {
		t.Fatal(err)
	}
	if err := dir.WriteFile(bundle.ManifestFile, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := removeRetired(dir, identity, files); err == nil {
		t.Fatal("deleted a replacement")
	}
	for _, pkg := range catalog.data.Packages {
		if _, err := dir.Stat(pkg.Archive); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCacheRefusesUnownedPaths(t *testing.T) {
	ctx, store := t.Context(), t.TempDir()
	active := initial(t, store)
	dir, c := fixture(t, 2, false)
	name := c.Revision + ".part"
	temp := filepath.Join(store, name)
	if err := os.Mkdir(temp, 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, bundle.ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	put(t, temp, bundle.ManifestFile, raw)
	put(t, temp, "notes", []byte("keep"))
	for _, entry := range []string{name, "../" + name, ".", guard, pointer, active.Revision + ".part"} {
		if err := RemoveCached(ctx, store, entry); err == nil {
			t.Fatal("removed", entry)
		}
	}
	if b, err := os.ReadFile(filepath.Join(temp, "notes")); err != nil || string(b) != "keep" {
		t.Fatal("foreign file changed", err)
	}
	if err := os.Remove(filepath.Join(temp, "notes")); err != nil {
		t.Fatal(err)
	}
	put(t, temp, c.Files[1].Path, []byte("incomplete"))
	if err := os.Rename(temp, temp+".removing"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveCached(ctx, store, name+".removing"); err != nil {
		t.Fatal(err)
	}
	if _, err := checked(ctx, store, active.Revision); err != nil {
		t.Fatal(err)
	}
}
