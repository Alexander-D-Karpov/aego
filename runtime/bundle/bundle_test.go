package bundle

import (
	"bytes"
	"os"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
)

func TestDataRoundTrip(t *testing.T) {
	idx := asset.NewIndex()
	id := ids.NewAssetID()
	idx.Put(asset.Entry{ID: id, Kind: asset.ArtScene, Name: "scenes/main", Source: "scenes/main.aescene",
		Artifacts: []asset.Artifact{{Kind: asset.ArtScene, Path: ArtifactPath("abc.scene"), Hash: "00", Size: 3}}})
	physics := &aetext.Node{Head: "physics", Fields: []aetext.Field{{Name: "gravity", Value: aetext.List(aetext.Int(0), aetext.Int(9))}}}
	in := &Data{Engine: "x", Profile: Release, Target: "linux/amd64", Index: idx, Game: Game{
		Name: "G", Module: "g", Version: "1.2.3", MainScene: id, Window: Window{Width: 640, Height: 360, Title: "T", AllowRecording: true},
		Defaults: &aetext.Node{Head: "defaults"}, Blocks: []*aetext.Node{physics},
	}}
	raw, err := EncodeData(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := DecodeData(raw, ManifestFile)
	if err != nil {
		t.Fatal(err)
	}
	if out.Game.ApplicationID() != "g" || bytes.Contains(raw, []byte("appId")) || out.Game.MainScene != id || out.Game.Window.Width != 640 || !out.Game.Window.AllowRecording || out.Game.Version != "1.2.3" || !out.Release() {
		t.Fatalf("game block did not survive: %+v", out.Game)
	}
	if out.Game.Block("physics") == nil || out.Game.Block("window") != nil {
		t.Fatal("section blocks are wrong")
	}
	e, ok := out.Index.Lookup(id)
	if !ok || e.Artifacts[0].Path != ArtifactPath("abc.scene") {
		t.Fatalf("index entry lost: %+v", e)
	}
}

func TestExportRoundTrip(t *testing.T) {
	in := &Export{AppID: "org.example.game", Engine: "e", Game: "G", Target: "darwin/arm64", Profile: Development, Binary: "G.app/Contents/MacOS/g", BinaryGzip: 7,
		Modules: []string{"engine", "script"}, Libs: []Lib{{Name: "SDL3", Link: "static", License: "licenses/SDL3.txt"}},
		Data: []Size{{Kind: "texture", Count: 2, Bytes: 10}}, Artifacts: 2, Hash: "ff"}
	out, err := DecodeExport(EncodeExport(in), ExportFile)
	if err != nil {
		t.Fatal(err)
	}
	broken := bytes.Replace(EncodeExport(in), []byte(in.AppID), []byte("../wrong"), 1)
	if _, err := DecodeExport(broken, ExportFile); err == nil {
		t.Fatal("invalid application ID accepted")
	}
	if out.AppID != in.AppID || out.Binary != in.Binary || out.BinaryGzip != 7 || len(out.Libs) != 1 || out.Libs[0].License != in.Libs[0].License || out.Data[0] != in.Data[0] || len(out.Modules) != 2 {
		t.Fatalf("export manifest did not survive: %+v", out)
	}
}

func TestPlanKeepsLinkedLevelsWithCommonIDPrefixSeparate(t *testing.T) {
	start, a, b, texture := ids.AssetID{Hi: 1}, ids.AssetID{Hi: 1, Lo: 1}, ids.AssetID{Hi: 1, Lo: 2}, ids.AssetID{Hi: 1, Lo: 3}
	idx := asset.NewIndex()
	for _, entry := range []asset.Entry{
		{ID: start, Kind: asset.ArtScene, Deps: []ids.AssetID{a}},
		{ID: a, Kind: asset.ArtScene, Deps: []ids.AssetID{b, texture}},
		{ID: b, Kind: asset.ArtScene, Deps: []ids.AssetID{a, texture}},
		{ID: texture, Kind: asset.ArtTexture},
	} {
		idx.Put(entry)
	}
	plan := BuildPlan(idx, start, []ids.AssetID{b, a, a})
	want := map[ids.AssetID]string{start: "core", a: "level:" + a.String(), b: "level:" + b.String(), texture: "shared"}
	if len(plan.Reasons) != len(want) {
		t.Fatalf("incomplete bundle plan: %+v", plan)
	}
	for _, reason := range plan.Reasons {
		if reason.Bundle != want[reason.AssetID] {
			t.Fatalf("asset %s assigned to %s, want %s", reason.AssetID, reason.Bundle, want[reason.AssetID])
		}
	}
}

func TestManifestFormats(t *testing.T) {
	var legacy *Data
	for _, file := range []string{"manifest-v1.aetext", "manifest-v2.aetext"} {
		raw, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		d, err := DecodeData(raw, file)
		if err != nil || d.Game.Module != "game" || d.Game.MainScene != (ids.AssetID{Lo: 1}) || (d.Archive != "") != (legacy != nil) {
			t.Fatal(file, err)
		}
		legacy = d
	}
	t.Log("format manifest/legacy checked")
	legacy.Packages = []Package{{ID: "core", Archive: legacy.Archive, Size: 160, Table: 90, Paths: []string{ArtifactsDir + "/main.aesc"}}}
	legacy.Archive = ""
	legacy.Generation = legacy.PackageGeneration()
	raw, err := EncodeData(legacy)
	if err != nil {
		t.Fatal(err)
	}
	d, err := DecodeData(raw, ManifestFile)
	if err != nil || d.Generation != legacy.Generation || len(d.Packages) != 1 {
		t.Fatal("package set", err)
	}
	t.Log("format manifest/current checked")
	for _, tc := range []struct{ name, before, after string }{
		{"unknown", "version=3", "version=99"}, {"damaged", legacy.Generation, "broken"},
	} {
		bad := bytes.Replace(raw, []byte(tc.before), []byte(tc.after), 1)
		got, err := DecodeData(bad, ManifestFile)
		if got != nil || !errs.Has(err, errs.AssetBadIndex) {
			t.Fatalf("%s: %v", tc.name, err)
		}
		t.Logf("format manifest/%s checked", tc.name)
	}
}
