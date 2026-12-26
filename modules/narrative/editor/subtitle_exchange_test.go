package editor

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/captions"
	"go.akarpov.ru/aego/format/locales"
)

func TestSubtitleFileExchange(t *testing.T) {
	dir := t.TempDir()
	table := &locales.Table{Version: locales.Version, Default: "en", Languages: []locales.Language{{Tag: "en"}, {Tag: "ru"}}}
	for _, name := range []string{"hail", "hello", "role"} {
		text := "No power"
		if name == "hail" {
			text = "No {@em}power{@/em}{@pause=150}"
		}
		if name == "role" {
			text = "Mira"
		}
		if err := table.Add("radio", name, "", text); err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := locales.Prepare(table)
	if err != nil {
		t.Fatal(err)
	}
	original, err := captions.Prepare([]captions.Cue{
		{ID: "one", Start: 0, End: mediatime.Second, Key: "radio.hail", Speaker: "radio.role", Region: "top", Priority: 3},
		{ID: "two", Start: mediatime.Second, End: 2 * mediatime.Second, Key: "radio.hello", Style: "end"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []captions.Format{captions.WebVTT, captions.SubRip} {
		name := "take." + string(format)
		data, err := localizedExport(original, catalog, "en", format)
		if bytes.Contains(data.Data, []byte("{@")) {
			t.Fatal("typing marker in subtitles")
		}
		if err != nil || len(data.Losses) != 2 {
			t.Fatal(err, data)
		}
		if _, err = localizedExport(original, catalog, "ru", format); err == nil {
			t.Fatal("silently exported absent translation")
		}
		if err = exportTitles(dir, name, format, data); err != nil {
			t.Fatal(err)
		}
		if err = exportTitles(dir, name, format, data); err == nil {
			t.Fatal("overwrote file")
		}
		raw, err := importTitles(dir, name, format)
		if err != nil {
			t.Fatal(err)
		}
		linked, err := relinkTitles(raw, original, catalog, "en")
		if err != nil || !slices.Equal(original.Cues(), linked.Cues()) {
			t.Fatal(format, err)
		}
		none, _ := captions.Prepare(nil)
		if _, err = relinkTitles(raw, none, catalog, "en"); err == nil {
			t.Fatal("merged ambiguous external line")
		}
		changed := bytes.ReplaceAll(data.Data, []byte("No power"), []byte("Not in translations"))
		if err = os.WriteFile(filepath.Join(dir, name), changed, 0644); err != nil {
			t.Fatal(err)
		}
		raw, err = importTitles(dir, name, format)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = relinkTitles(raw, original, catalog, "en"); err == nil {
			t.Fatal("ignored modified foreign text")
		}
		for _, bad := range []string{"../" + name, ".aego/" + name, "assets/../../" + name, "C:/" + name, name + ".exe"} {
			if titlePath(bad, format) {
				t.Errorf("accepted %s", bad)
			}
		}
	}
}
