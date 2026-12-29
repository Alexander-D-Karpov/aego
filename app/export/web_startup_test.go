package export

import (
	"slices"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs/pakfs"
)

func TestRangedStartupFollowsMainSceneAssetsOnly(t *testing.T) {
	idx := asset.NewIndex()
	archive := &pakfs.Archive{}
	id := func(i uint64) ids.AssetID { return ids.AssetID{Lo: i} }
	add := func(i uint64, name string, kind asset.ArtifactKind, children ...ids.AssetID) {
		idx.Put(asset.Entry{ID: id(i), Kind: kind, Deps: children, Artifacts: []asset.Artifact{{Kind: kind, Path: "data://artifacts/" + name}}})
		archive.Entries = append(archive.Entries, pakfs.Entry{Path: "artifacts/" + name, Offset: i * 10, CompressedSize: 5})
	}
	add(1, "start", asset.ArtScene, id(2), id(5), id(3))
	add(2, "radio", asset.ArtDialogue, id(3), id(9))
	add(3, "portrait", asset.ArtSpriteRegion, id(4))
	add(4, "page", asset.ArtTexture, id(3))
	add(5, "yard", asset.ArtScene, id(6))
	add(6, "later", asset.ArtTexture)
	add(7, "language", asset.ArtLocales)
	add(8, "bytecode", asset.ArtScript)
	add(9, "film", asset.ArtVideo)
	film, _ := idx.Lookup(id(9))
	film.Artifacts = append(film.Artifacts, asset.Artifact{Kind: asset.ArtVideoPage, Path: "data://artifacts/movie-page"})
	archive.Entries = append(archive.Entries, pakfs.Entry{Path: "artifacts/movie-page", Offset: 100, CompressedSize: 5})
	want := [][2]uint64{{10, 5}, {20, 5}, {30, 5}, {40, 5}, {70, 5}, {80, 5}, {90, 5}}
	if got := startupRanges(idx, id(1), archive); !slices.Equal(got, want) {
		t.Fatalf("preload ranges %v", got)
	}
	archive.Entries[3].CompressedSize = 32 << 20
	if got := startupRanges(idx, id(1), archive); !slices.Equal(got, slices.Delete(want, 3, 4)) {
		t.Fatal("budget", got)
	}
}

func startupRanges(idx *asset.Index, start ids.AssetID, pak *pakfs.Archive) [][2]uint64 {
	budget := newStartupBudget()
	return budget.ranges(idx, start, pak)
}

func TestSplitVideoPayload(t *testing.T) {
	start := ids.AssetID{Lo: 1}
	film := ids.AssetID{Lo: 2}
	other := ids.AssetID{Lo: 3}
	idx := asset.NewIndex()
	idx.Put(asset.Entry{ID: start, Kind: asset.ArtScene, Deps: []ids.AssetID{film}})
	idx.Put(asset.Entry{ID: film, Kind: asset.ArtVideo, Artifacts: []asset.Artifact{
		{Kind: asset.ArtVideo, Path: "data://artifacts/meta"},
		{Kind: asset.ArtVideoPage, Path: "data://artifacts/start"},
	}})
	idx.Put(asset.Entry{ID: other, Kind: asset.ArtScene, Deps: []ids.AssetID{{Lo: 4}}})
	idx.Put(asset.Entry{ID: ids.AssetID{Lo: 4}, Kind: asset.ArtVideo, Artifacts: []asset.Artifact{
		{Kind: asset.ArtVideoPage, Path: "data://artifacts/chapter"},
	}})
	data := &bundle.Data{Index: idx}
	data.Game.MainScene = start
	files := []pakfs.InputFile{
		{Kind: asset.ArtVideo, Path: "artifacts/meta"},
		{Kind: asset.ArtVideoPage, Path: "artifacts/start"},
		{Kind: asset.ArtVideoPage, Path: "artifacts/chapter"},
	}
	if got := groupsFor(data, files, false); len(got) != 1 || len(got["core"]) != len(files) {
		t.Fatal(got)
	}
	split := groupsFor(data, files, true)
	for i, key := range []string{"core", "shared", "level:" + other.String()} {
		if len(split[key]) != 1 || split[key][0].Path != files[i].Path {
			t.Fatal(key, split)
		}
	}
}
