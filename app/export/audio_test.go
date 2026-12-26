package export

import (
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/project"
)

func TestExportRequiresProjectAudioRoutes(t *testing.T) {
	p, err := project.Create(t.TempDir(), "mix", false)
	if err != nil {
		t.Fatal(err)
	}
	writeMaterialExportSource(t, p.Root, "scenes/main.aescene", `scene version=1 {
 node "0123456789abcdef0123456789abcdef" name="Console" enabled=false {
  component "audio.AudioSource2D" version=1 { output="small" }
  component "audio.AudioZone2D" version=1 { bus=music room="hall" send=0.25 }
 }
}`)
	s, closeSnapshot, err := Fresh(p)
	if err != nil {
		t.Fatal(err)
	}
	defer closeSnapshot()
	s.idx.Each(func(e *asset.Entry) {
		if e.Source == "scenes/main.aescene" {
			p.MainScene = e.ID
		}
	})
	ds := Check(p, s, "release", false)
	if !hasExportError(ds, CodeScene, `missing audio output "small"`) || !hasExportError(ds, CodeScene, `missing audio room send "hall"`) {
		t.Fatal(ds)
	}
	cfg := audio.ExampleMixer()
	p.SetBlock(cfg)
	if ds := Check(p, s, "release", false); Blocking(ds) != 0 {
		t.Fatal(ds)
	}
	for _, b := range cfg.Blocks {
		if to, ok := b.Field("to"); ok && to.Ident == "hall" {
			b.SetField("from", to)
		}
	}
	if ds := Check(p, s, "release", false); !hasExportError(ds, CodeImport, "hall -> hall") {
		t.Fatal("feedback accepted", ds)
	}
}

func TestExportRequiresClipAndEventOutput(t *testing.T) {
	s, files, _ := preparedMaterialSnapshot(t, "", "")
	res := &resolver{s: s}
	routing := audioRouting{names: audio.Buses, settings: &audio.MixSettings{}}
	for kind, raw := range map[asset.ArtifactKind][]byte{
		asset.ArtAudio: asset.EncodeAudio(&asset.AudioArtifact{Rate: 48000, Channels: 2, Bus: "retired"}),
		asset.ArtData:  []byte(`data version=1 type="audio.AudioEvent" { output="retired" }`),
	} {
		files["asset"] = raw
		e := asset.Entry{ID: ids.NewAssetID(), Kind: kind, Source: "asset", Artifacts: []asset.Artifact{{Kind: kind, Path: "cache://asset"}}}
		s.idx.Put(e)
		if ds := routing.checkAsset(res, &e, nil); !hasExportError(ds, CodeMissing, "retired") {
			t.Fatal(kind, ds)
		}
	}
}

func TestExportScoreChecksStemRecordings(t *testing.T) {
	s, files, _ := preparedMaterialSnapshot(t, "", "")
	p, err := project.Create(t.TempDir(), "score", false)
	if err != nil {
		t.Fatal(err)
	}
	add := func(path string, k asset.ArtifactKind, raw []byte) ids.AssetID {
		id := ids.NewAssetID()
		files[path] = raw
		s.idx.Put(asset.Entry{ID: id, Kind: k, Source: path, Artifacts: []asset.Artifact{{Kind: k, Path: "cache://" + path}}})
		return id
	}
	clip := func(n int64) []byte {
		return asset.EncodeAudio(&asset.AudioArtifact{Rate: 48000, Channels: 1, Frames: n, Gain: 1})
	}
	a, b := add("base", asset.ArtAudio, clip(48000)), add("drums", asset.ArtAudio, clip(47999))
	add("score.aedata", asset.ArtData, []byte(`data version=1 type="audio.MusicScore" {
 entry="a"
 sections=[{id="a" milliBPM=120000 beats=4 unit=4}]
 stems=[{section="a" id="base" clip=asset("`+a.String()+`") enabled=true gain=1.0}, {section="a" id="drums" clip=asset("`+b.String()+`") gain=1.0}]
}`))
	if ds := validate(p, s, false); !hasExportError(ds, CodeImport, "different rate, length or loop") {
		t.Fatal(ds)
	}
	files["drums"] = clip(48000)
	for _, d := range validate(p, s, false) {
		if d.Code == CodeImport || d.Code == CodeInternal {
			t.Fatal(d)
		}
	}
}
