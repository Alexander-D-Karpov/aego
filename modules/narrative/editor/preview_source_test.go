package editor

import (
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/vfs"
)

func TestPreviewTracksAllArtifactsOfOneClip(t *testing.T) {
	for _, kind := range []asset.ArtifactKind{asset.ArtAudio, asset.ArtVideo} {
		id := ids.NewAssetID()
		e := asset.Entry{ID: id, Kind: kind, Artifacts: []asset.Artifact{{Kind: kind, Path: "index", Hash: "first"}}}
		if kind == asset.ArtVideo {
			e.Artifacts = append(e.Artifacts, asset.Artifact{Kind: asset.ArtVideoPage, Path: "page", Hash: "second"})
		}
		idx := asset.NewIndex()
		idx.Put(e)
		l := loader.New(nil, nil, nil)
		fs, err := vfs.New()
		if err != nil {
			t.Fatal(err)
		}
		if err := l.Mount(idx, fs); err != nil {
			t.Fatal(err)
		}
		s := trackPreview(l, id, kind)
		l.Drop(ids.NewAssetID())
		if !s.current(l) || s.current(nil) || s.current(loader.New(nil, nil, nil)) {
			t.Fatal("preview lost its owner", kind)
		}
		live, _ := l.Index().Lookup(id)
		live.Artifacts[len(live.Artifacts)-1].Hash = "changed"
		l.Drop(ids.NewAssetID())
		for read := range 2 {
			if s.current(l) {
				t.Fatal("reimport did not invalidate the snapshot", kind, read)
			}
		}
		s = trackPreview(l, id, kind)
		l.Drop(id)
		if s.current(l) {
			t.Fatal("deleted clip still active", kind)
		}
	}
}
