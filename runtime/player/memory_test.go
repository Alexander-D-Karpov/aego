package player

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs/pakfs"
)

func TestMountBytes(t *testing.T) {
	raw, err := bundle.EncodeData(&bundle.Data{Engine: "test", Profile: bundle.Release, Target: "web", Index: asset.NewIndex()})
	if err != nil {
		t.Fatal(err)
	}
	d, v, err := MountBytes(&Bundle{Manifest: raw, Files: map[string][]byte{"artifacts/x.bin": []byte("hi")}})
	if err != nil {
		t.Fatal(err)
	}
	if !d.Release() {
		t.Fatalf("profile %q", d.Profile)
	}
	got, err := v.ReadFile(bundle.ArtifactPath("x.bin"))
	if err != nil || string(got) != "hi" {
		t.Fatalf("read %q %v", got, err)
	}
	if _, _, err := MountBytes(&Bundle{Manifest: []byte("not a manifest")}); err == nil {
		t.Fatal("a broken manifest mounted")
	}
}

func TestMountPackedManifestAndArchiveMustAgree(t *testing.T) {
	root := ids.NewAssetID()
	payload := []byte("prepared resource")
	path := "artifacts/basin.data"
	archive, err := pakfs.Build([]pakfs.InputFile{{Path: path, Kind: asset.ArtData, AssetID: root, Data: payload}})
	if err != nil {
		t.Fatal(err)
	}
	pak, err := pakfs.OpenBytes(archive)
	if err != nil {
		t.Fatal(err)
	}
	filename := hex.EncodeToString(pak.TableHash[:]) + ".aepak"
	sum := sha256.Sum256(payload)
	a := asset.Artifact{Kind: asset.ArtData, Path: bundle.Scheme + "://" + path, Size: int64(len(payload)), Hash: hex.EncodeToString(sum[:8])}
	for _, tc := range []struct {
		name   string
		change func(*asset.Artifact)
	}{
		{"ok", func(*asset.Artifact) {}},
		{"size", func(a *asset.Artifact) { a.Size++ }},
		{"hash", func(a *asset.Artifact) { a.Hash = "0000000000000000" }},
		{"kind", func(a *asset.Artifact) { a.Kind = asset.ArtTexture }},
		{"path", func(a *asset.Artifact) { a.Path += ".missing" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := a
			tc.change(&record)
			idx := asset.NewIndex()
			idx.Put(asset.Entry{ID: root, Kind: asset.ArtData, Artifacts: []asset.Artifact{record}})
			manifest, err := bundle.EncodeData(&bundle.Data{Archive: filename, Profile: bundle.Release, Index: idx})
			if err != nil {
				t.Fatal(err)
			}
			_, v, err := MountBytes(&Bundle{Manifest: manifest, Files: map[string][]byte{filename: archive}})
			if tc.name != "ok" {
				if err == nil {
					t.Fatal("inconsistent archive mounted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			f, err := v.Open(a.Path)
			if err != nil {
				t.Fatal(err)
			}
			v.Unmount(bundle.Scheme)
			defer f.Close()
			got, err := io.ReadAll(f)
			if err != nil || !bytes.Equal(got, payload) {
				t.Fatalf("reader after unmount: %q, %v", got, err)
			}
			if _, _, err := MountBytes(&Bundle{Manifest: manifest}); err == nil {
				t.Fatal("missing archive accepted")
			}
		})
	}
}

func TestReleaseRefusesDebugOverrides(t *testing.T) {
	raw, err := bundle.EncodeData(&bundle.Data{Engine: "test", Profile: bundle.Release, Target: "web", Index: asset.NewIndex()})
	if err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []Config{{Debug: true}, {scriptStep: true}} {
		cfg.Bundle = &Bundle{Manifest: raw}
		cfg.Headless = true
		if p, err := Open(cfg); err == nil || !strings.Contains(err.Error(), "debug mode requires") {
			if p != nil {
				p.Close()
			}
			t.Fatalf("unexpected result %v", err)
		}
	}
}
