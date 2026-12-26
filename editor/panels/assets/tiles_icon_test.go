package assets

import (
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/schema"
)

func TestTileSetAssetIcon(t *testing.T) {
	a := &pipeline.AssetInfo{Path: "assets/terrain.aetileset", Kind: asset.ArtTileSet}
	if got := assetIcon(a); got != "file.tileset" {
		t.Fatalf("assetIcon(%q, %q) = %q, want file.tileset", a.Path, a.Kind, got)
	}
}

func TestDataAssetIcon(t *testing.T) {
	type sample struct {
		V int32 `aego:"v"`
	}
	reg := schema.NewRegistry()
	td, err := schema.RegisterData[sample](reg, schema.Name("example.Score"))
	if err != nil {
		t.Fatal(err)
	}
	td.Icon = "example.notes"
	if err = reg.Freeze(); err != nil {
		t.Fatal(err)
	}
	p := Panel{d: Deps{Schema: reg, DataType: func(id ids.AssetID) (string, bool) { return td.FullName, !id.IsZero() }}}
	for _, v := range []struct {
		kind asset.ArtifactKind
		id   uint64
		want string
	}{{asset.ArtData, 1, td.Icon}, {asset.ArtData, 0, "file.data"}, {asset.ArtTable, 1, "file.table"}} {
		if got := p.documentIcon(&pipeline.AssetInfo{Kind: v.kind, ID: ids.AssetID{Lo: v.id}}); got != v.want {
			t.Fatal(v, got)
		}
	}
}
