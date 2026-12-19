package gameui

import (
	"aego/core/mathx"
	"aego/engine/i18n"
	"aego/format/locales"
	"testing"
)

func TestGameLanguagePreviewsAndOverflow(t *testing.T) {
	table := &locales.Table{Version: 1, Default: "en", Languages: []locales.Language{{Tag: "en"}, {Tag: "ru"}}}
	if err := table.Add("menu", "go", "", "Launch"); err != nil {
		t.Fatal(err)
	}
	if err := table.Set(0, "ru", "other", "Старт", locales.Ready); err != nil {
		t.Fatal(err)
	}
	prepared, err := locales.Prepare(table)
	if err != nil {
		t.Fatal(err)
	}
	catalog := i18n.NewGameCatalog(prepared)
	_, _, s := controls(t, controlSource(`button rect=[15,20,12,40] bindings=[{source=locale path="menu.go" target=text}]`, `button rect=[15,90,310,64] bindings=[{source=locale path="menu.go" target=text}]`))
	var a, b Preview
	defer a.Close()
	defer b.Close()
	draw := func(p *Preview, lang string, pseudo locales.Pseudo) {
		p.Configure(PreviewOptions{Catalog: catalog, Language: lang, Pseudo: pseudo})
		if _, err := p.Draw(nil, mathx.Rect{W: 400, H: 240}, 1, nil, s.template, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	draw(&a, "ru", locales.Pseudo{})
	draw(&b, "en", locales.Pseudo{})
	if a.Elements()[1].Text != "Старт" || b.Elements()[1].Text != "Launch" {
		t.Fatal("preview locale crossed worlds")
	}
	for _, expansion := range []int{30, 100} {
		draw(&b, "en", locales.Pseudo{Expansion: expansion, RTL: true})
		found := false
		for _, i := range b.AuditText() {
			if i.Reason == "overflow" {
				if i.Key != "menu.go" || i.Element != s.template.Items[1].Element.ID.String() || i.Actual <= i.Available {
					t.Fatalf("wrong target: %+v", i)
				}
				found = true
			}
		}
		if !found || !b.host.lang.game.RTL() {
			t.Fatalf("missing overflow or RTL %+v", b.AuditText())
		}
	}
	if a.Elements()[1].Text != "Старт" || table.Entries[0].Translations["en"].Forms["other"] != "Launch" {
		t.Fatal("preview mutated source")
	}
}
