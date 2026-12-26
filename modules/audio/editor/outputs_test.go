package editor

import (
	"slices"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/modules/audio"
)

func TestOutputReferencesProtectOverridesAndDraft(t *testing.T) {
	for _, src := range []string{
		`scene { node { component "audio.AudioSource2D" { output="radio" } } }`,
		`scene { node { component "audio.AudioZone2D" { room="radio" } } }`,
		`prefab { node { override "x" prop="audio.AudioSource2D.output" value="radio" {} } }`,
	} {
		if !sourceUsesOutput([]byte(src), "input", asset.ArtScene, "radio") || sourceUsesOutput([]byte(src), "input", asset.ArtScene, "rad") {
			t.Fatal(src)
		}
	}
	if src := []byte(`data type="audio.MusicScore" { stems=[{ output="radio" }] }`); !sourceUsesOutput(src, "score", asset.ArtData, "radio") || sourceUsesOutput(src, "score", asset.ArtData, "rad") {
		t.Fatal("score stem routing")
	}
	docs := document.NewManager(document.Options{Root: t.TempDir()})
	doc, err := docs.NewTransientAsset(ids.NewAssetID(), "assets/ack.aedata", "data", asset.ArtData, document.View|document.EditSource)
	if err != nil {
		t.Fatal(err)
	}
	ed := &context.Editor{Docs: docs}
	doc.Binding.Dirty = func() bool { return true }
	doc.Binding.PreviewSource = func() []byte { return []byte(`data type="audio.AudioEvent" { output="radio" }`) }
	cfg := &audio.MixSettings{}
	if got := references(ed, cfg, "radio"); !slices.Equal(got, []string{doc.Path}) {
		t.Fatal(got)
	}
	doc.Binding.PreviewSource = func() []byte { return []byte(`data type="audio.AudioEvent" { output="new" }`) }
	if got := references(ed, cfg, "radio"); len(got) > 0 {
		t.Fatal(got)
	}
}
