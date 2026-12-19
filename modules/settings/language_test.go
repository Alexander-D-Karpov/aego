package settings

import (
	"bytes"
	"testing"

	"aego/engine"
	"aego/engine/i18n"
	es "aego/engine/settings"
	"aego/format/locales"
	"aego/schema"
)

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
