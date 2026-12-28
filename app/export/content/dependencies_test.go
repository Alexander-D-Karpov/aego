package content

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs/pakfs"
)

func TestDependencyCycles(t *testing.T) {
	for _, format := range []string{"legacy", "current"} {
		for _, provider := range []string{"builtin", "extension"} {
			for _, source := range []string{"disk", "live"} {
				name := format + "/" + provider + "/" + source
				t.Run(name, func(t *testing.T) {
					checkCycles(t, name, format == "current", provider == "extension", source == "live")
				})
			}
		}
	}
}

func checkCycles(t *testing.T, name string, current, extension, live bool) {
	dir := t.TempDir()
	start, next, a, b := ids.AssetID{Lo: 1}, ids.AssetID{Lo: 2}, ids.AssetID{Lo: 3}, ids.AssetID{Lo: 4}
	kind := asset.ArtData
	if extension {
		kind = asset.ArtifactKind("archive.chapter")
	}
	d := &bundle.Data{Engine: "test", Profile: bundle.Release, Game: bundle.Game{Module: "archive", MainScene: start}, Target: "linux", Index: asset.NewIndex()}
	for _, entry := range []asset.Entry{
		{ID: start, Kind: asset.ArtScene, Deps: []ids.AssetID{next, a}},
		{ID: next, Kind: asset.ArtScene, Deps: []ids.AssetID{start}},
		{ID: a, Kind: kind, Deps: []ids.AssetID{b}},
		{ID: b, Kind: kind, Deps: []ids.AssetID{a}},
	} {
		raw := []byte(entry.ID.String())
		sum := sha256.Sum256(raw)
		entry.Artifacts = []asset.Artifact{{Path: bundle.ArtifactPath(entry.ID.String()), Hash: hex.EncodeToString(sum[:8]), Size: int64(len(raw)), Kind: entry.Kind}}
		d.Index.Put(entry)
	}
	pack := func(group string, ids ...ids.AssetID) {
		t.Helper()
		var list []pakfs.InputFile
		for _, id := range ids {
			e, _ := d.Index.Lookup(id)
			list = append(list, pakfs.InputFile{Path: strings.TrimPrefix(e.Artifacts[0].Path, bundle.Scheme+"://"), AssetID: id, Kind: e.Kind, Data: []byte(id.String()), Deps: e.Deps})
		}
		raw, err := pakfs.Build(list)
		if err != nil {
			t.Fatal(err)
		}
		archive, err := pakfs.OpenBytes(raw)
		if err != nil {
			t.Fatal(err)
		}
		pkg := bundle.Package{ID: group, Archive: hex.EncodeToString(archive.TableHash[:]) + ".aepak", Table: archive.TableSize(), Size: int64(len(raw))}
		for _, e := range archive.Entries {
			pkg.Paths = append(pkg.Paths, e.Path)
		}
		put(t, dir, pkg.Archive, raw)
		d.Packages = append(d.Packages, pkg)
	}
	level := "level:" + next.String()
	if current {
		pack("core", start, a, b)
		pack(level, next)
		d.Generation = d.PackageGeneration()
	} else {
		pack("core", start, next, a, b)
		d.Archive = d.Packages[0].Archive
		d.Packages = nil
	}
	roundtrip := func() *bundle.Data {
		t.Helper()
		data, err := bundle.EncodeData(d)
		if err != nil {
			t.Fatal(err)
		}
		put(t, dir, bundle.ManifestFile, data)
		raw, err := os.ReadFile(filepath.Join(dir, bundle.ManifestFile))
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := bundle.DecodeData(raw, bundle.ManifestFile)
		if err != nil {
			t.Fatal(err)
		}
		if live {
			return d
		}
		return decoded
	}
	base := roundtrip()
	if err := checkLoadOrder(base); err != nil {
		t.Fatal(err)
	}
	if current {
		if _, err := Verify(t.Context(), dir); err != nil {
			t.Fatal(err)
		}
	}
	plan := bundle.ProjectPlan(base.Index, start)
	if len(plan.Reasons) != 4 || len(plan.Missing) > 0 || len(plan.Unreached) > 0 {
		t.Fatal("incomplete closure", plan)
	}
	for _, reason := range plan.Reasons {
		if reason.AssetID == a && !slices.Contains(reason.Parents, b) {
			t.Fatal("lost cyclic reference", reason)
		}
	}
	graph := asset.NewDependencies(base.Index)
	if live {
		changed, _ := graph.Entry(a)
		changed.Deps = append(changed.Deps, b)
		if err := graph.Update(graph.Revision(), []asset.Entry{changed}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if path := graph.Shortest([]ids.AssetID{start}, b); !slices.Equal(path, []ids.AssetID{start, a, b}) {
		t.Fatal("non-minimal path", path)
	}
	if graph.Shortest([]ids.AssetID{start}, ids.AssetID{Lo: 10}) != nil {
		t.Fatal("phantom dependency")
	}
	t.Logf("dependencies %s/document-cycle checked", name)
	d.Index = base.Index.Clone()
	d.Archive = ""
	d.Packages = nil
	pack("core", start, a)
	pack(level, next, b)
	d.Generation = d.PackageGeneration()
	split := roundtrip()
	want := checkLoadOrder(split)
	if want == nil {
		t.Fatal("split mandatory cycle accepted")
	}
	for _, part := range []string{"package load cycle", "core", level, a.String(), b.String()} {
		if !strings.Contains(want.Error(), part) {
			t.Fatal("incomplete cause", want)
		}
	}
	if _, err := Inspect(t.Context(), dir); err == nil || err.Error() != want.Error() {
		t.Fatal("publication", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, bundle.ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := json.Marshal(Catalog{Generation: d.Generation, Format: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeCatalog(catalog, raw); err == nil || err.Error() != want.Error() {
		t.Fatal("incoming update", err)
	}
	slices.Reverse(split.Packages)
	if err := checkLoadOrder(split); err == nil || err.Error() != want.Error() {
		t.Fatal("unstable explanation", err)
	}
	t.Logf("dependencies %s/package-cycle checked", name)
}
