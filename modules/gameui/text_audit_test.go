package gameui

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/locales"
)

func TestIndicatorSpaceInTextLayout(t *testing.T) {
	h, k, s := controls(t, controlSource(
		`toggle rect=[0,0,64,38] text="Test"`,
		`checkbox rect=[0,40,140,44] text="Test"`,
		`radio rect=[0,90,140,44] group="route" key="a" text="Test"`,
		`toggle rect=[0,140,80,90] text="Test Test" wrapText=true`,
	))
	for i, space := range []float32{45, 34, 34} {
		size := h.measure(s, i+1, -1)
		if size.X < s.state[i+1].size.X+space || size.Y < 30 {
			t.Fatalf("missing space for control %d: %v", i+1, size)
		}
	}
	if got := s.state[4].run.Width; got <= 0 || got > 35 {
		t.Fatalf("label can overlap switch, wrapping width %v", got)
	}
	for _, v := range h.audit(k) {
		if v.Element == s.template.Items[1].Element.ID.String() && v.Reason == "overflow" && v.Available <= 19 {
			return
		}
	}
	t.Fatal("audit missed text under a switch")
}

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
