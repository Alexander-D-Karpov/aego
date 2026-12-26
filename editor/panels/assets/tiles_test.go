package assets

import (
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/code/highlight"
	"go.akarpov.ru/aego/editor/core/preview"
	"go.akarpov.ru/aego/ui/theme"
)

func TestDeclName(t *testing.T) {
	for _, c := range []struct {
		line string
		name string
		kind highlight.Kind
		ok   bool
	}{
		{"const FloorNormal float = -0.5", "FloorNormal", highlight.Constant, true},
		{"func TestIsFloor() {", "TestIsFloor", highlight.Function, true},
		{"func (p *Player) Update(dt float) {", "Update", highlight.Method, true},
		{"var speed = 3", "speed", highlight.Variable, true},
		{"type Enemy struct {", "Enemy", highlight.Type, true},
		{"// comment", "", 0, false},
	} {
		name, kind, ok := declName([]string{c.line})
		if name != c.name || kind != c.kind || ok != c.ok {
			t.Errorf("%q: got %q %d %v", c.line, name, kind, ok)
		}
	}
}

func TestLightFolderSheetsContrastWithPanel(t *testing.T) {
	light, dark := theme.Light(), theme.Editor()
	fill, border := folderSheetColors(&light)
	if theme.Contrast(fill, light.Panel) < 1.2 || theme.Contrast(border, fill) < 1.5 {
		t.Fatal("light folder sheets must be distinguishable from the panel and each other")
	}
	fill, border = folderSheetColors(&dark)
	if fill != dark.CardBg || border != dark.Border {
		t.Fatal("dark folder sheet colors changed")
	}
}

func TestFolderStackIncludesScriptsAndData(t *testing.T) {
	p := New(Deps{})
	p.items = []pipeline.AssetInfo{
		{ID: ids.AssetID{Lo: 1}, Path: "scripts/player/player.aes", Kind: asset.ArtScript},
		{ID: ids.AssetID{Lo: 2}, Path: "scripts/other.aes", Kind: asset.ArtScript},
		{ID: ids.AssetID{Lo: 3}, Path: "assets/data/settings.aedata", Kind: asset.ArtData},
		{ID: ids.AssetID{Lo: 4}, Path: "assets/data/values.aetable", Kind: asset.ArtTable},
	}
	if got := p.stack("scripts/player"); len(got) != 1 || got[0] != 0 {
		t.Fatalf("script previews = %v", got)
	}
	if got := p.stack("assets/data"); len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Fatalf("data previews = %v", got)
	}
}

func TestDocumentIconsYieldToRegisteredPreviews(t *testing.T) {
	thumbs := preview.New(preview.Deps{})
	p := Panel{d: Deps{Thumbs: thumbs}}
	for _, kind := range []asset.ArtifactKind{asset.ArtUIDocument, asset.ArtFont, asset.ArtLocales, asset.ArtDialogue, asset.ArtSequence} {
		if !p.useDocumentIcon(kind) {
			t.Fatalf("%s uses a generic text card", kind)
		}
		err := thumbs.Register(kind, preview.Handler{Version: "1", Build: func(*preview.Card) (bool, error) { return true, nil }})
		if err != nil || p.useDocumentIcon(kind) {
			t.Fatal(kind, err)
		}
	}
	if p.useDocumentIcon(asset.ArtTexture) {
		t.Fatal("texture preview hidden")
	}
}

func TestArtSourceHasDistinctIcon(t *testing.T) {
	for _, tc := range []struct {
		path string
		kind asset.ArtifactKind
		want string
	}{
		{"assets/mira.aedialogue", asset.ArtDialogue, "file.dialogue"},
		{"assets/yard.aesequence", asset.ArtSequence, "file.sequence"},
		{"assets/menu.aeui", asset.ArtUIDocument, "file.screen"},
		{"assets/lang.aeloc", asset.ArtLocales, "file.locales"},
		{"assets/book.aefamily", asset.ArtFont, "file.family"},
		{"assets/hero.aeart", asset.ArtTexture, "file.art"},
		{"assets/HERO.AEART", asset.ArtTexture, "file.art"},
		{"assets/hero.png", asset.ArtTexture, "file.texture"},
		{"assets/hero.aeart", asset.ArtAnim, "file.unknown"},
	} {
		a := &pipeline.AssetInfo{Path: tc.path, Kind: tc.kind}
		if got := assetIcon(a); got != tc.want {
			t.Errorf("assetIcon(%q, %q) = %q, want %q", tc.path, tc.kind, got, tc.want)
		}
	}
}
