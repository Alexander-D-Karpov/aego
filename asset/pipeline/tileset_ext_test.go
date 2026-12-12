package pipeline

import (
	"testing"

	"aego/asset"
)

func TestTileSetArtifactExtension(t *testing.T) {
	if got := artifactExt(asset.ArtTileSet); got != ".aets" {
		t.Fatalf("tileset artifact extension = %q, want .aets", got)
	}
}
