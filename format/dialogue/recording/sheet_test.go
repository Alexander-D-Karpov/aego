package recording

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"aego/core/ids"
	"aego/format/aetext"
	"aego/format/dialogue"
	"aego/format/locales"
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
