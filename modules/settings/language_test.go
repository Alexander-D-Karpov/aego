package settings

import (
	"bytes"
	"slices"
	"testing"

	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/locales"
)

func TestSettingsSearchChangesLanguageAndCategory(t *testing.T) {
	st := es.New()
	display, err := st.Register(es.Desc{ID: "display.uiScale", Title: "UI Scale", Owner: "display", Category: es.CategoryDisplay, Kind: schema.KindFloat64, Default: schema.Float64(1), Flags: es.User})
	if err != nil {
		t.Fatal(err)
	}
	audio, err := st.Register(es.Desc{ID: "audio.bus.music.volume", Title: "Music Volume", Owner: "audio", Category: es.CategoryAudio, Kind: schema.KindFloat64, Default: schema.Float64(1), Flags: es.User})
	if err != nil {
		t.Fatal(err)
	}
	st.Freeze()
	v := NewView(st, engine.NewWorld("settings search"))
	v.Select(es.CategoryDisplay)
	check := func(keys ...es.Key) {
		t.Helper()
		if !slices.Equal(v.keys, keys) {
			t.Fatalf("language %q, query %q, category %q: got %v, want %v", v.ed.Language, v.search, v.cat, v.keys, keys)
		}
	}
	v.ed.Language = "en"
	v.search = "audio.bus.music"
	v.refresh()
	check(audio)
	v.Select(es.CategoryDisplay)
	check(display)
	v.search = "  "
	v.refresh()
	check(display)
	v.search = "ГРОМКОСТЬ МУЗЫКИ"
	v.refresh()
	check()
	v.setLanguage("ru")
	check(audio)
	v.setLanguage("en")
	check()
}

func TestLanguageTagMigration(t *testing.T) {
	m := New()
	w := engine.NewWorld("player")
	m.worlds = []*engine.World{w}
	g := &i18n.Game{}
	w.SetService(i18n.GameService, g)
	selectTags := func(tags ...string) {
		table := &locales.Table{Default: "en", Version: 1}
		for _, tag := range tags {
			table.Languages = append(table.Languages, locales.Language{Tag: tag})
		}
		p, err := locales.Prepare(table)
		if err != nil {
			t.Fatal(err)
		}
		r := g.Begin(i18n.NewGameCatalog(p), "auto", nil, locales.Pseudo{})
		s, err := r.Prepare(nil)
		if err != nil || !g.Publish(r, s) {
			t.Fatal(err)
		}
	}
	selectTags("ru", "en", "ja")
	check := func(data []byte, tag string) []byte {
		st := es.New()
		if err := st.OwnerVersion(es.OwnerVersion{Owner: ID, Version: 2, Migrate: migrateLanguage}); err != nil {
			t.Fatal(err)
		}
		k, err := st.Register(es.Desc{ID: KeyLanguage, Owner: ID, Kind: schema.KindString, Default: schema.String("auto"), Suggestions: m.languageChoices, Validate: language, Flags: es.User})
		if err != nil {
			t.Fatal(err)
		}
		st.Freeze()
		if err := st.LoadProfile(data, "test"); err != nil || st.Value(k).S != tag {
			t.Fatalf("%v %s wanted %q for %s", err, st.Value(k).S, tag, data)
		}
		if err := g.Change(st.Value(k).S, nil, locales.Pseudo{}, nil); err != nil {
			t.Fatal(err)
		}
		return st.EncodeProfile()
	}
	for old, tag := range map[string]string{"0": "auto", "1": "en", "2": "ru", "auto": "auto", "en": "en", "ru": "ru", `"ja"`: "ja"} {
		b := check([]byte("profile version=1 { settings { language="+old+" } }"), tag)
		selectTags("en", "ja", "ru")
		if next := check(b, tag); !bytes.Equal(b, next) {
			t.Fatalf("non-idempotent migration %s vs %s", b, next)
		}
		selectTags("en")
		check(b, tag)
		if g.Language() != "en" {
			t.Fatalf("unexpected fallback %s", g.Language())
		}
		selectTags("ru", "en", "ja")
	}
}
