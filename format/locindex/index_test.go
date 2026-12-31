package locindex

import (
	"testing"

	"go.akarpov.ru/aego/format/locales"
)

func TestUses(t *testing.T) {
	tab := &locales.Table{Version: 1, Default: "en", Languages: []locales.Language{{Tag: "en"}, {Tag: "ru"}}, Dynamic: []string{"dyn."}}
	for _, item := range []struct{ d, k string }{{"menu", "go"}, {"dyn", "wave"}, {"menu", "out"}} {
		if err := tab.Add(item.d, item.k, "", "Hi"); err != nil {
			t.Fatal(err)
		}
	}
	if err := tab.Set(0, "ru", "other", "Да", locales.Ready); err != nil {
		t.Fatal(err)
	}
	if err := tab.Set(0, "en", "other", "Hello", locales.Ready); err != nil {
		t.Fatal(err)
	}
	if !tab.Entries[0].Stale("ru", "en") {
		t.Fatal("missed stale")
	}
	if err := tab.Rename(0, "start"); err != nil {
		t.Fatal(err)
	}
	p, err := locales.Prepare(tab)
	if err != nil {
		t.Fatal(err)
	}
	i := New(p)
	err = i.Script("demo.aes", []byte(`// ui.Translate("menu.out")
 ui.Translate("menu.go")
 ui.Translate("dyn."+name)
 ui.Translate("missing.key")`))
	if err != nil || i.Unused(&tab.Entries[0]) || i.Unused(&tab.Entries[1]) || !i.Unused(&tab.Entries[2]) || len(i.Missing) != 1 || len(i.Dynamic) != 1 || i.ByID[tab.Entries[0].ID][0].Line != 2 {
		t.Fatalf("index %+v %v", i, err)
	}
}
