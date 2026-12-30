package pakfs

import (
	"bytes"
	"os"
	"runtime"
	"strings"
	"testing"
	"weak"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/vfs"
)

func TestPakBuildReadAndCorruptRejection(t *testing.T) {
	id1 := ids.NewAssetID()
	id2 := ids.NewAssetID()

	sceneNode, err := aetext.Parse([]byte("scene version=1 {\n  node \"00000000000000000000000000000001\" name=\"Player\" enabled=true layers=1 {}\n}\n"), "main.aescene")
	if err != nil {
		t.Fatal(err)
	}
	aescBytes := sceneio.EncodeAESC(sceneNode)
	if !sceneio.IsAESC(aescBytes) {
		t.Fatal("EncodeAESC did not produce valid AESC magic")
	}
	decodedScene, err := sceneio.DecodeAESC(aescBytes, "main.aesc")
	if err != nil || len(decodedScene.Blocks) != 1 {
		t.Fatalf("DecodeAESC failed: %v", err)
	}

	pakData, err := Build([]InputFile{
		{Path: "artifacts/main.aesc", AssetID: id1, Kind: asset.ArtScene, Codec: CodecFlate, Data: aescBytes},
		{Path: "artifacts/raw.bin", AssetID: id2, Kind: asset.ArtData, Codec: CodecStored, Data: bytes.Repeat([]byte("AEGO"), 256)},
	})
	if err != nil {
		t.Fatal(err)
	}

	arch, err := OpenBytes(pakData)
	if err != nil {
		t.Fatal(err)
	}
	if err := arch.VerifyAll(); err != nil {
		t.Fatal(err)
	}
	gotAESC, err := arch.ReadEntry("artifacts/main.aesc")
	if err != nil || !bytes.Equal(gotAESC, aescBytes) {
		t.Fatalf("ReadEntry mismatch: %v", err)
	}

	if _, err := Build([]InputFile{{Path: "../outside.bin", Data: []byte("bad")}}); err == nil {
		t.Fatal("path traversal was accepted")
	}

	if _, err := Build([]InputFile{
		{Path: "a.bin", AssetID: id1, Data: []byte("1")},
		{Path: "b.bin", AssetID: id1, Data: []byte("2")},
	}); err == nil {
		t.Fatal("duplicate AssetID was accepted")
	}

	corrupted := bytes.Clone(pakData)
	corrupted[HeaderSize+2] ^= 0xFF
	corruptArch, err := OpenBytes(corrupted)
	if err == nil {
		if err := corruptArch.VerifyAll(); err == nil {
			t.Fatal("corrupted payload passed VerifyAll")
		}
	}
}

// Keep closed handles reachable as a paused editor or rewind history can do. Releasing them must drop both the archive and the decoded entry.
func TestReleasedLevelHandlesDropArchive(t *testing.T) {
	core, err := Build([]InputFile{{Path: "shared", Data: []byte("shared material")}})
	if err != nil {
		t.Fatal(err)
	}
	shared, err := OpenBytes(core)
	if err != nil {
		t.Fatal(err)
	}
	fs, err := vfs.New(vfs.Mount{Scheme: "bundle", Source: shared})
	if err != nil {
		t.Fatal(err)
	}
	defer fs.Unmount("bundle")
	content, err := Build([]InputFile{{Path: "level", Data: make([]byte, 1<<20), Codec: CodecFlate}})
	if err != nil {
		t.Fatal(err)
	}
	var retained []any
	var archives []weak.Pointer[Archive]
	for range 16 {
		level, err := OpenBytes(content)
		if err != nil {
			t.Fatal(err)
		}
		archives = append(archives, weak.Make(level))
		tok, err := fs.MountWithToken(vfs.Mount{Scheme: "bundle", Source: level})
		if err != nil {
			t.Fatal(err)
		}
		lease, ok := fs.AcquireLease(tok)
		if !ok {
			t.Fatal("missing lease")
		}
		f, err := fs.Open("bundle://level")
		if err != nil {
			t.Fatal(err)
		}
		if !fs.UnmountToken(tok) {
			t.Fatal("mount disappeared")
		}
		if _, err := f.Read(make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		lease.Release()
		retained = append(retained, lease, f)
		if data, err := fs.ReadFile("bundle://shared"); err != nil || string(data) != "shared material" {
			t.Fatal("lost shared material")
		}
	}
	runtime.GC()
	for _, handle := range archives {
		if handle.Value() != nil {
			t.Fatal("closed level still retains archive")
		}
	}
	runtime.KeepAlive(retained)
}

func TestPackageFormats(t *testing.T) {
	raw, err := os.ReadFile("testdata/level-0.15.1.aepak")
	if err != nil {
		t.Fatal(err)
	}
	current, err := Build([]InputFile{{Path: "artifacts/level.bin", AssetID: ids.AssetID{Lo: 1}, Kind: asset.ArtData, Codec: CodecFlate, Data: []byte("level")}})
	if err != nil {
		t.Fatal(err)
	}
	for i, data := range [][]byte{raw, current} {
		a, err := OpenBytes(data)
		if err != nil {
			t.Fatal(err)
		}
		got, err := a.ReadEntry("artifacts/level.bin")
		if err != nil || string(got) != "level" {
			t.Fatal("payload", err)
		}
		t.Logf("format package/%s checked", []string{"legacy", "current"}[i])
	}
	for _, tc := range []struct {
		name   string
		at     int
		reason string
	}{
		{"unknown", 4, "unsupported version"}, {"damaged", 20, "table hash mismatch"},
	} {
		bad := bytes.Clone(current)
		bad[tc.at] ^= 128
		a, err := OpenBytes(bad)
		if a != nil || !errs.Has(err, errs.AssetBadArtifact) || !strings.Contains(err.Error(), tc.reason) {
			t.Fatalf("%s: %v", tc.name, err)
		}
		t.Logf("format package/%s checked", tc.name)
	}
}
