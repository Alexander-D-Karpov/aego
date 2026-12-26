package gameui

import (
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/fontpack"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/render/text/shaped"
)

type testFaces struct {
	testMount
	data map[ids.AssetID][]byte
}

func (f *testFaces) FontData(id ids.AssetID) ([]byte, bool) { raw, ok := f.data[id]; return raw, ok }

func stationFonts(t *testing.T) (*testFaces, fontpack.Profile, *locales.Prepared, ids.AssetID) {
	t.Helper()
	read := func(filename string) []byte {
		raw, err := os.ReadFile("../../examples/ui-coop/assets/" + filename)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	src := &testFaces{data: map[ids.AssetID][]byte{}}
	family, err := fontpack.ParseProfile(read("station.aefamily"))
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range family.IDs() {
		name := []string{"StationSans.ttf", "NotoSansArabic-Regular.ttf", "StationCJK.otf"}[i]
		raw, err := fontpack.Encode(read(name), read(name+".license.txt"))
		if err != nil {
			t.Fatal(err)
		}
		src.data[id] = raw
	}
	catalog, err := locales.Parse(read("station.aeloc"))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ids.ParseAssetID(catalog.Languages[0].Fonts[0])
	src.data[id], err = family.Binary()
	if err != nil {
		t.Fatal(err)
	}
	return src, family, catalog, id
}

func TestFontProfileLanguagesAndSubstitution(t *testing.T) {
	src, family, catalog, id := stationFonts(t)
	var store fontStore
	if err := store.checkCatalog(src, catalog); err != nil {
		t.Fatal(err)
	}
	catalog.Entries[0].Translations["ru"].Forms["other"] = "Статус 🪐"
	if err := store.checkCatalog(src, catalog); err == nil || !strings.Contains(err.Error(), "station.title") {
		t.Fatal("unsupported static translation passed", err)
	}
	var p FontPreview
	defer p.Close()
	if err := p.Draw(nil, mathx.Rect{W: 520, H: 240}, nil, src, family, 1); err != nil || p.Problem != nil || p.Missing > 0 || len(p.Used) != 3 {
		t.Fatalf("%v, %v, %d, %v", err, p.Problem, p.Missing, p.Used)
	}
	for _, face := range p.Used {
		if face.Glyphs == 0 || face.Metrics.Units == 0 {
			t.Fatalf("unused fallback %+v", face)
		}
	}
	f, err := store.family(src, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	text := "日本語「東京駅」"
	fit := func(txt string) bool {
		l, e := store.shaper.Layout(f, shaped.Request{Size: 24, Text: txt, Language: "ja"})
		return e == nil && l.Missing == 0 && l.Width <= 87
	}
	if x := ellipsize(text, "…", fit); x == text || !strings.HasSuffix(x, "…") || !fit(x) {
		t.Fatal("ellipsis", x)
	}
}
