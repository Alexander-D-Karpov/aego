package export

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/tests/storyreplay"
	"go.akarpov.ru/aego/vfs/pakfs"
)

func TestBranchArchives(t *testing.T) {
	p := watchProject(t)
	if _, err := storyreplay.AddBranchTakes(p.Root); err != nil {
		t.Fatal(err)
	}
	snap, close, err := Fresh(p)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	for _, target := range []Target{{OS: "linux", Arch: "amd64"}, webTarget} {
		t.Run(target.String(), func(t *testing.T) {
			out := t.TempDir()
			j := job{p: p, t: target, snap: snap, profile: bundle.Release, out: out, l: layoutFor(target, out, p), opt: Options{Split: true}, rep: &Report{}}
			if ds := checkInputs(p, snap, bundle.Release, false, &j); Blocking(ds) > 0 {
				t.Fatalf("release: %+v", ds)
			}
			if err := j.data(); err != nil {
				t.Fatal(err)
			}
			game, v, err := player.Mount(j.l.data)
			if err != nil {
				t.Fatal(err)
			}
			defer v.Unmount(bundle.Scheme)
			layout := j.rep.Layout
			var stored, prepared, archives int64
			seen := map[string]pakfs.Entry{}
			for _, pkg := range game.Packages {
				raw, err := os.ReadFile(filepath.Join(j.l.data, pkg.Archive))
				if err != nil {
					t.Fatal(err)
				}
				archives += int64(len(raw))
				a, err := pakfs.OpenBytes(raw)
				if err != nil {
					t.Fatal(err)
				}
				if err = a.VerifyAll(); err != nil {
					t.Fatal(err)
				}
				for _, entry := range a.Entries {
					if _, ok := seen[entry.Path]; ok {
						t.Fatal("repeated block", entry.Path)
					}
					seen[entry.Path] = entry
					stored += int64(entry.CompressedSize)
					prepared += int64(entry.UncompressedSize)
				}
			}
			if len(seen) != len(layout.Blocks) || archives != layout.ArchiveBytes || stored != layout.Payload || prepared != layout.Prepared {
				t.Fatalf("archive bytes %d/%d payload %d/%d prepared %d/%d", archives, layout.ArchiveBytes, stored, layout.Payload, prepared, layout.Prepared)
			}
			for _, id := range []string{"15a10000000000000000000000000003", "15a10000000000000000000000000004"} {
				target, err := ids.ParseAssetID(id)
				if err != nil {
					t.Fatal(err)
				}
				clip, ok := game.Index.Lookup(target)
				if !ok || len(clip.Artifacts) == 0 {
					t.Fatal("missing take", id)
				}
				for _, art := range clip.Artifacts {
					path := strings.TrimPrefix(art.Path, bundle.Scheme+"://")
					entry, ok := seen[path]
					if !ok || int64(entry.UncompressedSize) != art.Size {
						t.Fatal("missing bytes", path)
					}
					idx := slices.IndexFunc(layout.Blocks, func(b Block) bool { return b.Path == path })
					if idx < 0 || !slices.Contains(layout.Blocks[idx].Owners, id) || int64(entry.CompressedSize) != layout.Blocks[idx].Physical {
						t.Fatal("incorrect clip accounting", path)
					}
				}
			}
			t.Logf("verified %d physical blocks in %d packages, %d stored bytes", len(seen), len(game.Packages), stored)
		})
	}
}
