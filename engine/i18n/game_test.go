package i18n

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/locales"
)

func ready(forms map[string]string) locales.Translation {
	return locales.Translation{State: locales.Ready, Revision: 1, Source: 1, Forms: forms}
}
func fixture() *locales.Table {
	tr := map[string]locales.Translation{
		"ru": ready(map[string]string{"one": "{n} предмет", "few": "{n} предмета", "many": "{n} предметов", "other": "{n} предмета"}),
		"en": ready(map[string]string{"one": "{n} item", "other": "{n} items"}),
		"ar": ready(map[string]string{"zero": "zero", "one": "one", "two": "two", "few": "few", "many": "many", "other": "other"}),
		"ja": ready(map[string]string{"other": "{n}個"}),
	}
	table := &locales.Table{Version: 1, Default: "en"}
	for _, tag := range []string{"ru", "en", "ar", "ja", "pt", "zh-Hant", "zh", "fr", "fr-CA"} {
		table.Languages = append(table.Languages, locales.Language{Tag: tag})
	}
	table.Entries = []locales.Entry{{ID: ids.NewNodeID().String(), Domain: "hud", Name: "items", Count: "n", Params: []locales.Param{{Name: "n", Type: "number", Optional: true}}, Translations: tr}}
	return table
}
func load(t *testing.T, tab *locales.Table, pref string) *Game {
	t.Helper()
	raw, err := tab.Write()
	if err != nil {
		t.Fatal(err)
	}
	p, err := locales.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	blob, err := p.Binary()
	if err != nil {
		t.Fatal(err)
	}
	p, err = locales.Decode(blob)
	if err != nil {
		t.Fatal(err)
	}
	g := &Game{}
	ticket := g.Begin(NewGameCatalog(p), pref, nil, locales.Pseudo{})
	s, err := ticket.Prepare(nil)
	if err != nil || !g.Publish(ticket, s) {
		t.Fatalf("publish %v", err)
	}
	return g
}

func TestGameCardinal(t *testing.T) {
	table := fixture()
	g := load(t, table, "ru")
	for _, tc := range []struct{ lang, values, category, suffix string }{
		{"ru", "1 21 101 -1 -21", "one", " предмет"},
		{"ru", "2 3 4 22", "few", " предмета"},
		{"ru", "0 5 11 12 14 25 111 -9223372036854775808 9223372036854775807", "many", " предметов"},
		{"ru", "1.0 1.5 -21.0", "other", " предмета"},
		{"en", "1", "one", " item"}, {"en", "2 1.0", "other", " items"},
		{"ja", "0 1 2", "other", "個"},
		{"ar", "0", "zero", ""}, {"ar", "1", "one", ""}, {"ar", "2", "two", ""}, {"ar", "3", "few", ""}, {"ar", "11", "many", ""}, {"ar", "100", "other", ""},
	} {
		if err := g.Change(tc.lang, nil, locales.Pseudo{}, nil); err != nil {
			t.Fatal(err)
		}
		for _, n := range strings.Fields(tc.values) {
			got := g.Translate("hud.items", locales.Args{"n": locales.Decimal(n)})
			want := n + tc.suffix
			if tc.lang == "ru" {
				want = strings.ReplaceAll(want, ".", ",")
			}
			if tc.lang == "ar" {
				want = tc.category
			}
			if got.Language != tc.lang || got.Category != tc.category || got.Text != want {
				t.Errorf("%s %s: %+v want %s", tc.lang, n, got, want)
			}
		}
	}
	delete(table.Entries[0].Translations, "ru")
	g = load(t, table, "ru")
	if r := g.Translate("hud.items", locales.Args{"n": locales.Int(21)}); r.Text != "21 items" || r.Language != "en" {
		t.Fatal(r)
	}
	for _, v := range []locales.Value{locales.Text("1"), locales.Float(math.Inf(1)), locales.Float(math.NaN())} {
		if r := g.Translate("hud.items", locales.Args{"n": v}); r.Found {
			t.Fatal(r)
		}
	}
	if len(g.Problems()) != 1 {
		t.Fatal(g.Problems())
	}
}

func TestGameLocaleGraph(t *testing.T) {
	table := fixture()
	table.Languages[8].Fallback = []string{"pt"}
	p, err := locales.Prepare(table)
	if err != nil {
		t.Fatal(err)
	}
	for code, want := range map[string][]string{
		"pt_BR": {"pt", "en"}, "zH-HANT-TW": {"zh-Hant", "en"}, "zh-TW": {"zh-Hant", "en"}, "fr-CA": {"fr-CA", "pt", "fr", "en"}, "auto": {"ja", "en"},
	} {
		got, err := p.Graph.Chain(code, []string{"no_NO", "ja_JP.UTF-8", "en"})
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v %v", code, got, err)
		}
	}
	table.Languages[7].Fallback = []string{"fr-CA"}
	if _, err = locales.Prepare(table); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatal(err)
	}
}

func TestGameLocaleEmptyMissingAndParameters(t *testing.T) {
	table := fixture()
	tr := table.Entries[0].Translations
	tr["ru"].Forms["one"] = ""
	g := load(t, table, "ru")
	if r := g.Translate("hud.items", locales.Args{"n": locales.Int(1)}); !r.Found || r.Text != "" {
		t.Fatal(r)
	}
	for range 4 {
		if g.Translate("unknown", nil).Text != "[unknown]" {
			t.Fail()
		}
	}
	if len(g.Problems()) != 1 {
		t.Fatal(g.Problems())
	}
	e := &table.Entries[0]
	e.Params = append(e.Params, locales.Param{Name: "player", Type: locales.String})
	e.Translations = map[string]locales.Translation{"en": ready(map[string]string{"other": "{{{player}}}: {n}"}), "ru": ready(map[string]string{"other": "{n} для {player}"})}
	g = load(t, table, "ru")
	arg := "<em>{n}</em>"
	args := locales.Args{"n": locales.Int(math.MinInt64), "player": locales.Text(arg)}
	if got := g.Translate(e.ID, args); got.Text != fmt.Sprint(int64(math.MinInt64), " для ", arg) {
		t.Fatal(got)
	}
	for _, n := range []int{0, 30, 100} {
		if err := g.Change("en", nil, locales.Pseudo{Expansion: n, RTL: n > 0}, nil); err != nil {
			t.Fatal(err)
		}
		text := g.Translate("hud.items", args).Text
		if !strings.Contains(text, arg) || n == 0 && text != "{"+arg+"}: -9223372036854775808" {
			t.Fatal(text)
		}
	}
	e.Translations["en"].Forms["other"] = "{bad}"
	if _, err := locales.Prepare(table); err == nil || !strings.Contains(err.Error(), "en/other: byte 1") {
		t.Fatal(err)
	}
}
func TestGameLateResource(t *testing.T) {
	base, ar := ids.NewAssetID(), ids.NewAssetID()
	table := fixture()
	table.Media = []locales.Media{{Kind: "texture", Base: base.String(), Variants: map[string]string{"ar": ar.String()}}}
	g := load(t, table, "ru")
	var calls int
	g.OnChange(func() { calls++ })
	ticket := g.Begin(g.catalog, "ar", nil, locales.Pseudo{})
	late, err := ticket.Prepare(nil)
	if err != nil || late.Media(base) != ar {
		t.Fatal(err)
	}
	if err = g.Change("en", nil, locales.Pseudo{}, nil); err != nil {
		t.Fatal(err)
	}
	if g.Publish(ticket, late) || g.Media(base) != base || g.Language() != "en" || calls != 1 {
		t.Fatal("stale publication")
	}
	if err = g.Change("ar", nil, locales.Pseudo{}, func(ids.AssetID, string) bool { return false }); err == nil || g.Language() != "en" || calls != 1 {
		t.Fatal("partial publication")
	}
}
