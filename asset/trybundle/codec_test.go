package trybundle

import (
	"crypto/sha256"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/animation/anim"
)

func TestPreparedControllerRequiresItsClipOnEncodeAndDecode(t *testing.T) {
	clipID := ids.AssetID{Lo: 41}
	graph := anim.Graph{States: []anim.State{{Name: "Lunge", Clip: clipID, Speed: 1}}}
	controller := anim.MarshalGraph(&graph)
	bundle := &asset.TryArtifacts{
		SourceHash: sha256.Sum256(controller),
		Assets: []asset.TryAsset{
			{ID: clipID, Kind: asset.ArtAnim, Artifacts: []asset.TryArtifact{{Kind: asset.ArtAnim, Data: anim.Marshal(&anim.Clip{Length: 1})}}},
			{ID: ids.AssetID{Lo: 42}, Kind: asset.ArtCtrl, Artifacts: []asset.TryArtifact{{Kind: asset.ArtCtrl, Data: controller}}},
		},
	}
	if _, err := Encode(bundle); err == nil {
		t.Fatal("encoder accepted an undeclared clip")
	}
	// Build a correctly checksummed packet carrying the invalid dependency list.
	wire := asset.TryArtifactCodec{Animation: func(asset.TryArtifact, func(ids.AssetID) error) error { return nil }}
	bad, err := wire.Encode(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(bad); err == nil {
		t.Fatal("decoder accepted an undeclared clip")
	}
	bundle.Assets[1].Deps = []ids.AssetID{clipID}
	good, err := Encode(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(good); err != nil {
		t.Fatal(err)
	}
}
