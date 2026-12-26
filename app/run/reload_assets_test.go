package run

import (
	"testing"

	"go.akarpov.ru/aego/app"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/loader"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/gpu/null"
	"go.akarpov.ru/aego/render/texture"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/vfs"
	"go.akarpov.ru/aego/vfs/memfs"
)

func TestReloadRemovesOldAtlasOnlyAfterSuccessfulSwap(t *testing.T) {
	old, replacement := ids.NewAssetID(), ids.NewAssetID()
	image := asset.EncodeTexture(&asset.TextureArtifact{Width: 1, Height: 1, Format: gpu.TexRGBA8, Pixels: []byte{255, 255, 255, 255}})
	files, err := vfs.New(vfs.Mount{Scheme: "cache", Source: memfs.New(map[string][]byte{"old.aetex": image, "bad.aetex": []byte("broken")})})
	if err != nil {
		t.Fatal(err)
	}
	index := asset.NewIndex()
	index.Put(asset.Entry{ID: old, Kind: asset.ArtAtlasPage, Artifacts: []asset.Artifact{{Kind: asset.ArtAtlasPage, Path: "cache://old.aetex"}}})
	device := null.New()
	l := loader.New(device, texture.NewUploader(device), log.Nop())
	defer l.Close()
	if err := l.Mount(index, files); err != nil {
		t.Fatal(err)
	}
	before, ok := l.Texture(old)
	if !ok {
		t.Fatal("old atlas not loaded")
	}
	a := &App{Host: &app.Host{Pipeline: &pipeline.Pipeline{}, Loader: l}, log: log.Nop().With(log.Engine)}
	a.applyBatch(&pipeline.Batch{Removed: []ids.AssetID{old}, Imported: []asset.Entry{{ID: replacement, Kind: asset.ArtAtlasPage, Artifacts: []asset.Artifact{{Kind: asset.ArtAtlasPage, Path: "cache://bad.aetex"}}}}})
	if after, ok := l.Texture(old); !ok || after != before {
		t.Fatal("failed candidate deleted the live atlas")
	}
	a.applyBatch(&pipeline.Batch{Removed: []ids.AssetID{old}})
	if _, ok := l.Texture(old); ok {
		t.Fatal("a removal-only batch left the deleted atlas resident")
	}
}

func TestLoadInvalidPortalDestinationKeepsScene(t *testing.T) {
	original, broken := ids.NewAssetID(), ids.NewAssetID()
	files, err := vfs.New(vfs.Mount{Scheme: "cache", Source: memfs.New(map[string][]byte{"bad.aesc": []byte("scene {")})})
	if err != nil {
		t.Fatal(err)
	}
	index := asset.NewIndex()
	index.Put(asset.Entry{ID: broken, Kind: asset.ArtScene, Artifacts: []asset.Artifact{{Kind: asset.ArtScene, Path: "cache://bad.aesc"}}})
	device := null.New()
	l := loader.New(device, texture.NewUploader(device), log.Nop())
	defer l.Close()
	if err := l.Mount(index, files); err != nil {
		t.Fatal(err)
	}
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	current := scene.New(types, l, scene.Options{})
	a := &App{Host: &app.Host{Types: types, Loader: l}, Scene: current, sceneID: original, log: log.Nop().With(log.Engine)}
	if err := a.LoadScene(broken); err == nil || a.SceneID() != original || a.Scene != current {
		t.Fatalf("invalid destination changed active scene: id %v, err %v", a.SceneID(), err)
	}
}
