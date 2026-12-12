package assets

import (
	"testing"

	"aego/asset"
	"aego/asset/pipeline"
)

func TestTileSetAssetIcon(t *testing.T) {
	a := &pipeline.AssetInfo{Path: "assets/terrain.aetileset", Kind: asset.ArtTileSet}
	if got := assetIcon(a); got != "file.tileset" {
		t.Fatalf("assetIcon(%q, %q) = %q, want file.tileset", a.Path, a.Kind, got)
	}
}
