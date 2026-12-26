package editor

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/captions"
	"go.akarpov.ru/aego/format/dialogue/recording"
	"go.akarpov.ru/aego/format/locales"
)

func TestBulkRecordingsOneUndo(t *testing.T) {
	v, _ := graphDocuments(t)
	source := []byte(`dialogue version=1 {
 entry id="start"{name="start" next={id="offer" to="one"}}
 line id="one"{text="radio.go" next={id="go" to="two"}}
 line id="two"{text="radio.go" next={id="again" to="end"}}
 end id="end"{result="ok"}
 }`)
	if err := v.doc.Binding.ApplySource(v.rev, source); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	before := bytes.Clone(v.doc.Source.Code.Bytes())
	table := &locales.Table{Version: 1, Default: "en", Languages: []locales.Language{{Tag: "en"}}}
	if err := table.Add("radio", "go", "", "Restore power."); err != nil {
		t.Fatal(err)
	}
	v.lines.loaded = true
	v.lines.table = &locales.Prepared{Table: table, Keys: map[string]int{"radio.go": 0}}
	v.booth.open = true
	v.rebuildSheet()
	rows := v.booth.rows
	if len(rows) != 2 {
		t.Fatal(rows, v.editErr)
	}
	extra := rows[0]
	extra.Take, extra.File = "stage", "take-two.wav"
	returned := append(rows, extra)
	var files []recording.File
	for _, row := range returned {
		files = append(files, recording.File{Name: row.File, Clip: ids.NewAssetID()})
	}
	p, err := recording.Preview(v.graph, rows, returned, files)
	if err != nil || p.Adds != 3 {
		t.Fatal(p, err)
	}
	v.booth.plan = p
	if err = v.applySheet(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	first, ok := v.graph.ActiveTake("one", "en")
	if !ok || first.ID != "radio" || len(v.graph.Takes("one")) != 2 {
		t.Fatal(first)
	}
	if err = v.activateRecording(extra); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	second, ok := v.graph.ActiveTake("one", "en")
	if !ok || second.ID != "stage" {
		t.Fatal(second)
	}
	if err = v.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if restored, _ := v.graph.ActiveTake("one", "en"); restored != first {
		t.Fatal(restored)
	}
	if err = v.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if !bytes.Equal(before, v.doc.Source.Code.Bytes()) || len(v.graph.Dependencies()) != 0 {
		t.Fatalf("undo %s", aetext.Write(v.parsed))
	}
	if err = v.doc.Binding.Redo(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if len(v.graph.Dependencies()) != 3 {
		t.Fatal("incomplete redo")
	}
}

func TestLocalizedReadingWarnings(t *testing.T) {
	measure := func(text string) float32 { return float32(len([]rune(text))) }
	cue := captions.Cue{End: mediatime.Second}
	for _, tc := range []struct {
		text, lang string
		length     mediatime.Tick
		warn       bool
	}{
		{"ábc 👩‍💻", "en", mediatime.Second, false},
		{"12345678901", "ja", mediatime.Second, true},
		{"12345678901", "en", mediatime.Second, false},
		{"word", "en", mediatime.Second - 1, true},
		{"a\nb\nc\nd", "ru", 0, true},
		{"longunbreakabletext", "en", 0, true},
	} {
		if got := readingHint(tc.text, tc.lang, cue, tc.length, 15, measure); (got != "") != tc.warn {
			t.Fatal(tc, got)
		}
	}
}
