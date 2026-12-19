package locales

import (
	"bytes"
	"strings"
	"testing"
)

func fixture(t *testing.T) *Table {
	t.Helper()
	table := &Table{Version: 1, Default: "en", Languages: []Language{{Tag: "en"}, {Tag: "ru"}}, Entries: []Entry{
		{ID: "44444444444444445555555555555555", Name: "box", Domain: "hud", Context: "hold", Note: "Notes, \"quotes\"\n日本", Params: []Param{{Name: "n", Type: Integer, Optional: true}}, Count: "n", Translations: map[string]Translation{
			"ru": {State: Ready, Source: 1, Revision: 1, Forms: map[string]string{"one": "один", "few": "{n} ящика", "many": "{n} ящиков", "other": "{n} шт."}},
			"en": {State: Ready, Source: 1, Revision: 1, Forms: map[string]string{"one": "one", "other": "a, \"b\"\r\n{n} crates"}},
		}},
		{ID: "11111111111111112222222222222222", Name: "label", Domain: "hud", Translations: map[string]Translation{
			"en": {State: Ready, Source: 1, Revision: 1, Forms: map[string]string{"other": "Caption"}},
			"ru": {State: Fuzzy, Source: 1, Revision: 1, Forms: map[string]string{"other": ""}},
		}},
	}}
	if _, err := Prepare(table); err != nil {
		t.Fatal(err)
	}
	return table
}

func TestExchange(t *testing.T) {
	table := fixture(t)
	original, _ := table.Write()
	for _, format := range []string{"json", "csv", "po"} {
		for _, lang := range []string{"en", "ru"} {
			b, err := table.Export(format, lang)
			if err != nil {
				t.Fatal(err)
			}
			next, _ := table.Export(format, lang)
			if !bytes.Equal(b, next) {
				t.Fatal("unstable export")
			}
			for range 2 {
				plan, err := table.Import(format, append([]byte{0xef, 0xbb, 0xbf}, b...), nil)
				if err != nil {
					t.Fatalf("%s: %v", format, err)
				}
				if plan.Skipped == 0 || plan.Replaced != 0 {
					t.Fatal(plan)
				}
				restored, err := plan.Apply(table)
				if err != nil {
					t.Fatal(err)
				}
				result, _ := restored.Write()
				if !bytes.Equal(original, result) {
					t.Fatalf("%s changed data %s", format, result)
				}
			}
		}
	}
}

func TestExchangeRejectsPartialAndConflictingEdits(t *testing.T) {
	table := fixture(t)
	saved := table.Clone()
	po, _ := table.Export("po", "ru")
	for _, b := range [][]byte{bytes.ReplaceAll(po, []byte("n%10"), []byte("f(n)")), bytes.ReplaceAll(po, []byte("{n}"), []byte("{x}")), bytes.ReplaceAll(po, []byte("msgstr[2]"), []byte("msgstr[0]"))} {
		if _, err := table.Import("po", b, nil); err == nil {
			t.Fatal("bad PO accepted")
		}
	}
	csv, _ := table.Export("csv", "")
	duplicate := append(bytes.Clone(csv), bytes.ReplaceAll(csv[bytes.IndexByte(csv, '\n')+1:], []byte(",ru,"), []byte(",RU,"))...)
	if _, err := table.Import("csv", duplicate, nil); err == nil {
		t.Fatal("duplicate CSV accepted")
	}
	data, _ := table.Write()
	if _, err := Parse(bytes.Replace(data, []byte(`"Version": 1`), []byte(`"Version": 0, "Version": 1`), 1)); err == nil {
		t.Fatal("duplicate JSON accepted")
	}
	patch := bytes.ReplaceAll(po, []byte("один"), []byte("новый"))
	plan, err := table.Import("po", patch, nil)
	if err != nil || plan.Replaced != 1 {
		t.Fatalf("%+v %v", plan, err)
	}
	next, err := plan.Apply(table)
	if err != nil {
		t.Fatal(err)
	}
	if next.Entries[0].Translations["ru"].Revision != 2 {
		t.Fatal("revision not bumped")
	}
	again, err := next.Import("po", patch, nil)
	if err != nil || again.Conflicts != 0 || again.Replaced != 0 {
		t.Fatalf("repeated import: %+v %v", again, err)
	}
	table.Entries[0].Translations["ru"].Forms["one"] = "правка"
	if _, err := plan.Apply(table); err == nil {
		t.Fatal("stale preview committed")
	}
	conflict, err := table.Import("po", patch, saved)
	if err != nil || conflict.Conflicts != 1 {
		t.Fatalf("%+v %v", conflict, err)
	}
	if _, err = conflict.Apply(table); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatal(err)
	}
	if table.Entries[0].Translations["ru"].Forms["one"] != "правка" {
		t.Fatal("partial application")
	}
}
