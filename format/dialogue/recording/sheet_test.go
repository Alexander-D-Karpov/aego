package recording

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/locales"
)

func TestRecordingRoundTripAndStale(t *testing.T) {
	d, err := dialogue.Parse([]byte(`dialogue version=1 {
 entry id="start"{name="start" next={id="go" to="one"}}
 line id="one"{text="radio.hail" note="=test" next={id="more" to="two"}}
 line id="two"{text="radio.hail" next={id="done" to="out"}}
 end id="out"{result="ok"}
 }`), "test")
	if err != nil {
		t.Fatal(err)
	}
	locale := &locales.Table{Version: 1, Default: "en", Languages: []locales.Language{{Tag: "en"}, {Tag: "ru"}}}
	if err = locale.Add("radio", "hail", "", "'Hello, operator!"); err != nil {
		t.Fatal(err)
	}
	e := &locale.Entries[0]
	e.Translations["ru"] = locales.Translation{State: locales.Ready, Revision: 3, Source: e.Translations["en"].Revision, Forms: map[string]string{locales.Other: "Слушаю,\nоператор!"}}
	graph := ids.NewAssetID()
	table := &locales.Prepared{Table: locale, Keys: map[string]int{"radio.hail": 0}}
	raw := d.Source()
	rows, err := Sheet(graph, "main", raw, d.Graph(), table)
	if err != nil || len(rows) != 4 {
		t.Fatal(rows, err)
	}
	if rows[0].File == rows[2].File || rows[0].Notes != "=test" {
		t.Fatal(rows)
	}
	for _, ext := range []string{".csv", ".json"} {
		data, err := Encode(rows, ext)
		if err != nil {
			t.Fatal(err)
		}
		if ext == ".csv" && !bytes.Contains(data, []byte("'=test")) {
			t.Fatal("formula")
		}
		out, err := Decode(data, ext)
		if err != nil || !slices.Equal(rows, out) {
			t.Fatal(out, err)
		}
		if _, err := Decode(append(data, '!'), ext); err == nil {
			t.Fatal("trailing data")
		}
		if _, err := Decode(bytes.Replace(data, []byte(rows[0].File), []byte("../foo.wav"), 1), ext); err == nil {
			t.Fatal("accepted path")
		}
	}
	var files []File
	for _, row := range rows {
		files = append(files, File{row.File, ids.NewAssetID()})
	}
	files = append(files, File{"unrelated.wav", ids.NewAssetID()})
	p, err := Preview(d.Graph(), rows, rows, files)
	if err != nil || p.Adds != 4 || p.Changes[4].Status != "extra" {
		t.Fatal(p, err)
	}
	next, err := p.Apply(raw)
	if err != nil || bytes.Equal(aetext.Write(next), d.Text()) || !bytes.Equal(aetext.Write(raw), d.Text()) {
		t.Fatal("mutated original", err)
	}
	ready, err := dialogue.Parse(aetext.Write(next), "ready")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Apply(next); err == nil {
		t.Fatal("stale plan applied")
	}
	if p, err = Preview(ready.Graph(), rows, rows, files); err != nil || p.Adds != 0 {
		t.Fatal("repeat imported twice", p, err)
	}
	files[0].Clip = ids.NewAssetID()
	files = append(files, File{strings.ToUpper(files[1].Name), ids.NewAssetID()})
	rows[2].Source++
	p, err = Preview(ready.Graph(), rows, rows[:2], files)
	if err != nil || p.Adds != 0 || p.Changes[0].Status != "protected" || p.Changes[1].Status != "ambiguous" {
		t.Fatal("candidate or manual override", p, err)
	}
	current := slices.Clone(rows)
	current[2].Source++
	p, err = Preview(d.Graph(), current, rows, files[:3])
	if err != nil || p.Adds != 2 || p.Changes[2].Status != "stale" || p.Changes[3].Status != "missing" {
		t.Fatal("stale or missing", p, err)
	}
}

func TestReimportChangedPerformance(t *testing.T) {
	src := `dialogue version=1 {
 speakers=[{id="mira" name="radio.operator" portraits=[
    {emotion="neutral" sprite=asset("15000000000000000000000000000001")},
    {emotion="relief" sprite=asset("15000000000000000000000000000002")}
 ]}]
 entry id="begin" {name="start" next={id="call" to="one"}}
 line id="one" {speaker="mira" text="radio.go" next={id="ask" to="two"}}
 line id="two" {speaker="mira" text="radio.go" next={id="end" to="done"}}
 end id="done" {result="ok"}
}`
	parse := func(raw []byte) *dialogue.Document {
		t.Helper()
		d, err := dialogue.Parse(raw, "radio")
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := parse([]byte(src))
	table := &locales.Table{Version: 1, Default: "en", Languages: []locales.Language{{Tag: "en"}, {Tag: "ru"}}}
	if err := table.Add("radio", "go", "", "Restore power."); err != nil {
		t.Fatal(err)
	}
	if err := table.Set(0, "ru", locales.Other, "Верните питание.", locales.Ready); err != nil {
		t.Fatal(err)
	}
	graph := ids.NewAssetID()
	sheet := func(doc *dialogue.Document) []Row {
		t.Helper()
		catalog, err := locales.Prepare(table)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := Sheet(graph, "station", doc.Source(), doc.Graph(), catalog)
		if err != nil || len(rows) != 4 {
			t.Fatal(rows, err)
		}
		return rows
	}
	exported := sheet(d)
	data, err := Encode(exported, ".csv")
	if err != nil {
		t.Fatal(err)
	}
	returned, err := Decode(data, ".csv")
	if err != nil {
		t.Fatal(err)
	}
	files := []File{{Name: "discarded.wav", Clip: ids.NewAssetID()}}
	for _, r := range returned {
		files = append(files, File{Name: r.File, Clip: ids.NewAssetID()})
	}
	plan, err := Preview(d.Graph(), exported, returned, files)
	if err != nil || plan.Adds != 4 {
		t.Fatal(plan, err)
	}
	withTakes, err := plan.Apply(d.Source())
	if err != nil {
		t.Fatal(err)
	}
	current := parse(aetext.Write(withTakes))
	for i, row := range returned {
		take, ok := current.Graph().ActiveTake(row.LineID, row.Locale)
		if !ok || take.Clip != files[i+1].Clip {
			t.Fatal("identical lines crossed", row, take)
		}
	}
	if err := table.Set(0, "en", locales.Other, "Restart the generator.", locales.Ready); err != nil {
		t.Fatal(err)
	}
	reviewed := sheet(current)
	again, err := Preview(current.Graph(), reviewed, returned, files)
	if err != nil || again.Adds != 0 || len(again.Changes) != 5 {
		t.Fatal(again, err)
	}
	for _, c := range again.Changes {
		if c.File == "discarded.wav" && c.Status != "extra" || c.File != "discarded.wav" && c.Status != "stale" {
			t.Fatal(c)
		}
	}
	unchanged, err := again.Apply(current.Source())
	if err != nil || !bytes.Equal(aetext.Write(unchanged), current.Text()) {
		t.Fatal("old recording overwrote an assignment", err)
	}
	if err := table.Set(0, "ru", locales.Other, "Перезапустите генератор.", locales.Ready); err != nil {
		t.Fatal(err)
	}
	next := parse([]byte(strings.Replace(src, `id="one" {speaker="mira"`, `id="one" {speaker="mira" emotion="relief"`, 1)))
	currentRows := sheet(d)
	after, err := Preview(next.Graph(), sheet(next), currentRows, files)
	if err != nil || after.Adds != 2 {
		t.Fatal("expected stale direction for both languages of the first line", after, err)
	}
	for _, c := range after.Changes {
		if c.LineID == "one" && c.Status != "stale" || c.LineID == "two" && c.Status != "add" {
			t.Fatal(c)
		}
	}
	note := parse([]byte(strings.Replace(src, `id="one" {speaker="mira"`, `id="one" {speaker="mira" note="Whisper"`, 1)))
	changed, err := Preview(note.Graph(), sheet(note), currentRows, files)
	if err != nil || changed.Adds != 2 {
		t.Fatal(changed, err)
	}
}
