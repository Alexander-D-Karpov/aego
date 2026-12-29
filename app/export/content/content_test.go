package content

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs/pakfs"
)

func put(t *testing.T, dir, name string, b []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T, variant byte, remove bool) (string, *Catalog) {
	t.Helper()
	dir := t.TempDir()
	d := &bundle.Data{Engine: "test", Target: "linux", Profile: bundle.Release, Game: bundle.Game{Module: "game", Version: "1", MainScene: ids.AssetID{Lo: 1}}, Index: asset.NewIndex()}
	var files []pakfs.InputFile
	add := func(key uint64, kind asset.ArtifactKind, raw []byte) {
		id := ids.AssetID{Lo: key}
		sum := sha256.Sum256(raw)
		path := bundle.ArtifactsDir + "/" + hex.EncodeToString(sum[:12]) + "." + string(kind)
		files = append(files, pakfs.InputFile{Path: path, AssetID: id, Kind: kind, Data: raw})
		d.Index.Put(asset.Entry{ID: id, Kind: kind, Artifacts: []asset.Artifact{{Path: "data://" + path, Kind: kind, Hash: hex.EncodeToString(sum[:8]), Size: int64(len(raw))}}})
	}
	flush := func(name string) {
		raw, err := pakfs.Build(files)
		if err != nil {
			t.Fatal(err)
		}
		a, err := pakfs.OpenBytes(raw)
		if err != nil {
			t.Fatal(err)
		}
		p := bundle.Package{ID: name, Archive: hex.EncodeToString(a.TableHash[:]) + ".aepak", Size: int64(len(raw)), Table: a.TableSize()}
		for _, e := range a.Entries {
			p.Paths = append(p.Paths, e.Path)
		}
		put(t, dir, p.Archive, raw)
		d.Packages = append(d.Packages, p)
		files = nil
	}
	add(1, asset.ArtScene, []byte("start"))
	add(2, asset.ArtScript, []byte("bytecode"))
	flush("core")
	add(3, asset.ArtScene, []byte("chapter"))
	add(4, asset.ArtTexture, bytes.Repeat([]byte{variant}, 4096))
	add(5, asset.ArtTexture, bytes.Repeat([]byte{99}, 2<<20))
	if !remove {
		add(6, asset.ArtTexture, []byte("deleted"))
	}
	flush("level:" + (ids.AssetID{Lo: 3}).String())
	d.Generation = d.PackageGeneration()
	raw, err := bundle.EncodeData(d)
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, bundle.ManifestFile, raw)
	c, err := Verify(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, CatalogFile, raw)
	return dir, c
}

func initial(t *testing.T, store string) *Catalog {
	t.Helper()
	dir, c := fixture(t, 1, false)
	trial, err := Stage(t.Context(), dir, store, c.Revision, DefaultQuota)
	if err != nil || trial.Current != "" || trial.Trial != c.Revision || trial.Transferred != c.Bytes {
		t.Fatal(trial, err)
	}
	active, err := Select(t.Context(), store, c.Revision, false)
	if err != nil || active.Current != c.Revision {
		t.Fatal(active, err)
	}
	return c
}

func TestDeltaAndRollback(t *testing.T) {
	ctx := t.Context()
	store := filepath.Join(t.TempDir(), "content")
	before := initial(t, store)
	dir, c := fixture(t, 2, false)
	plan, err := Compare(before, c)
	if err != nil || len(plan.Changed) != 1 || len(plan.Added)+len(plan.Removed) != 0 || plan.Transfer >= c.Bytes/10 || plan.Reuse < 2<<20 {
		t.Fatal(plan, err)
	}
	if _, err = Stage(ctx, dir, store, c.Revision, plan.Peak-1); err == nil {
		t.Fatal("quota ignored")
	}
	trial, err := Stage(ctx, dir, store, c.Revision, plan.Peak)
	if err != nil || trial.Transferred != plan.Transfer || trial.Reused != plan.Reuse || trial.Current != before.Revision {
		t.Fatal(trial, err)
	}
	t.Logf("clean %d B, transferred %d B, reused %d B, peak data %d B", c.Bytes, trial.Transferred, trial.Reused, trial.Plan.Peak)
	for _, f := range c.Files {
		src, err := os.ReadFile(filepath.Join(dir, f.Path))
		if err != nil {
			t.Fatal(err)
		}
		dst, err := os.ReadFile(filepath.Join(trial.Directory, f.Path))
		if err != nil || !bytes.Equal(src, dst) {
			t.Fatal(f.Path, err)
		}
	}
	if _, err := Select(ctx, store, before.Revision, false); err == nil {
		t.Fatal("stale confirmation")
	}
	if s, err := Select(ctx, store, c.Revision, false); err != nil || s.Previous != before.Revision || s.Current != c.Revision {
		t.Fatal(s, err)
	}
	if s, err := Select(ctx, store, c.Revision, true); err != nil || s.Current != before.Revision {
		t.Fatal(s, err)
	}
}

func TestInterruptedTransferAndRemoval(t *testing.T) {
	store := filepath.Join(t.TempDir(), "store")
	old := initial(t, store)
	dir, c := fixture(t, 3, true)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Stage(ctx, dir, store, c.Revision, DefaultQuota); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	path := c.Files[2].Path
	good, err := os.ReadFile(filepath.Join(dir, path))
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, path, good[:len(good)-1])
	if _, err = Stage(t.Context(), dir, store, c.Revision, DefaultQuota); err == nil {
		t.Fatal("truncated update installed")
	}
	if sel, err := Status(store); err != nil || sel.Current != old.Revision || sel.Trial != "" {
		t.Fatal(sel, err)
	}
	put(t, dir, path, good)
	resumed, err := Stage(t.Context(), dir, store, c.Revision, DefaultQuota)
	if err != nil || resumed.Resumed == 0 || resumed.Transferred+resumed.Resumed+resumed.Reused != c.Bytes {
		t.Fatal(resumed, err)
	}
	if !slices.Equal(resumed.Plan.Removed, []string{(ids.AssetID{Lo: 6}).String()}) {
		t.Fatal(resumed.Plan)
	}
	if _, ok := c.data.Index.Lookup(ids.AssetID{Lo: 6}); ok {
		t.Fatal("removed asset present")
	}
	if sel, err := Select(t.Context(), store, c.Revision, true); err != nil || sel.Current != old.Revision || sel.Trial != "" {
		t.Fatal(sel, err)
	}
}

func TestIncompatibleUpdateAndLock(t *testing.T) {
	dir, c := fixture(t, 1, false)
	next, err := ReadCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	next.Project = "foreign"
	if _, err := Compare(c, next); err == nil {
		t.Fatal("other project")
	}
	next.Project = c.Project
	next.AppID = "org.example.beta"
	next.data.Game.AppID = next.AppID
	if _, err := Compare(c, next); err == nil {
		t.Fatal("other application ID")
	}
	next.data.Game.AppID = ""
	next.AppID = ""
	e, _ := next.data.Index.Lookup(ids.AssetID{Lo: 2})
	e.Artifacts[0].Hash = "different"
	if _, err := Compare(c, next); err == nil {
		t.Fatal("code changed")
	}
	store := filepath.Join(t.TempDir(), "store")
	_, closeStore, err := lock(store, true)
	if err != nil {
		t.Fatal(err)
	}
	defer closeStore()
	if _, err := Stage(t.Context(), dir, store, c.Revision, DefaultQuota); err == nil {
		t.Fatal("concurrent writer")
	}
	if _, err := Stage(t.Context(), dir, dir, c.Revision, DefaultQuota); err == nil {
		t.Fatal("foreign store")
	}
}

func TestResumeProtectsForeignFiles(t *testing.T) {
	dir, c := fixture(t, 2, false)
	store := filepath.Join(t.TempDir(), "versions")
	old := initial(t, store)
	partial := filepath.Join(store, c.Revision+".part")
	if err := os.Mkdir(partial, 0700); err != nil {
		t.Fatal(err)
	}
	put(t, partial, "foreign", []byte("extra"))
	if _, err := Stage(t.Context(), dir, store, c.Revision, old.Bytes+c.Bytes-1); err == nil {
		t.Fatal("unexpected file credited against quota")
	}
	if err := os.Remove(filepath.Join(partial, "foreign")); err != nil {
		t.Fatal(err)
	}
	original := []byte("original")
	put(t, dir, "outside", original)
	outside := filepath.Join(dir, "outside")
	if err := os.Link(outside, filepath.Join(partial, c.Files[0].Path)); err != nil {
		t.Fatal(err)
	}
	if _, err := Stage(t.Context(), dir, store, c.Revision, DefaultQuota); err == nil {
		t.Fatal("accepted linked partial file")
	}
	if got, err := os.ReadFile(outside); err != nil || !bytes.Equal(got, original) {
		t.Fatal("external file changed", err)
	}
	if state, err := Status(store); err != nil || state.Current != old.Revision || state.Trial != "" {
		t.Fatal(state, err)
	}
}

func TestResumeAcrossInitializationAndDifferentTrial(t *testing.T) {
	dir, c := fixture(t, 2, false)
	for _, point := range []string{"mkdir", "lock", "next"} {
		t.Run(point, func(t *testing.T) {
			store := t.TempDir()
			if point != "mkdir" {
				put(t, store, guard, nil)
			}
			if point == "next" {
				put(t, store, pointer+".next", []byte("{"))
			}
			first, err := Stage(t.Context(), dir, store, c.Revision, DefaultQuota)
			if err != nil || first.Trial != c.Revision {
				t.Fatal(first, err)
			}
			if _, err := Select(t.Context(), store, c.Revision, false); err != nil {
				t.Fatal(err)
			}
			other, next := fixture(t, 3, false)
			partial := filepath.Join(store, digest([]byte("obsolete"))+".part")
			if err := os.Mkdir(partial, 0700); err != nil {
				t.Fatal(err)
			}
			put(t, partial, "partial", []byte("old"))
			trial, err := Stage(t.Context(), other, store, next.Revision, c.Bytes+next.Bytes+3)
			if err != nil || trial.Plan.Peak != c.Bytes+next.Bytes+3 || trial.Current != c.Revision {
				t.Fatal(trial, err)
			}
		})
	}
}

func TestContentApplicationBoundary(t *testing.T) {
	ctx, store := t.Context(), filepath.Join(t.TempDir(), "versions")
	base := initial(t, store)
	dir, next := fixture(t, 2, false)
	d := next.data
	d.Game.AppID = "org.example.beta"
	d.Generation = d.PackageGeneration()
	raw, err := bundle.EncodeData(d)
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, bundle.ManifestFile, raw)
	c, err := Verify(ctx, dir)
	if err != nil || c.AppID != d.Game.AppID || c.Project != base.Project || c.Generation == next.Generation {
		t.Fatal(c, err)
	}
	for _, id := range []string{"", c.AppID} {
		copy := *c
		copy.AppID = id
		b, err := json.Marshal(copy)
		if err != nil {
			t.Fatal(err)
		}
		put(t, dir, CatalogFile, b)
		if _, err := ReadCatalog(dir); (err == nil) != (id == c.AppID) {
			t.Fatalf("application ID %q: %v", id, err)
		}
	}
	if _, err := Stage(ctx, dir, store, c.Revision, DefaultQuota); err == nil {
		t.Fatal("staged content for another application")
	}
	if active, err := Status(store); err != nil || active.Current != base.Revision || active.Trial != "" {
		t.Fatal(active, err)
	}
}
