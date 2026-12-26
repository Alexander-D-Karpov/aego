package editor

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/format/locales"
)

func TestLiveDialogueSearchAndUndo(t *testing.T) {
	v, _ := graphDocuments(t)
	ed := v.ed
	if err := ed.Docs.Handlers().Register(document.Handler{
		ID: "test.translations", Kinds: []asset.ArtifactKind{asset.ArtLocales}, Extensions: []string{".aeloc"}, TextSource: true, Capabilities: document.View | document.EditSource,
		Open: func(d *document.AssetDocument) error {
			d.Source.ValidateSave = func(p []byte) error { _, err := locales.Parse(p); return err }
			ed.BindSourceJournal(d)
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	table := &locales.Table{Version: 1, Default: "en", Languages: []locales.Language{{Tag: "en"}, {Tag: "ru"}}}
	if err := table.Add("dialogue", "accept", "", "Listen"); err != nil {
		t.Fatal(err)
	}
	if err := table.Set(0, "ru", "other", "Слушать", locales.Ready); err != nil {
		t.Fatal(err)
	}
	raw, err := table.Write()
	if err != nil {
		t.Fatal(err)
	}
	req := document.AssetRequest{Asset: ids.NewAssetID(), Path: "assets/text.aeloc", Kind: asset.ArtLocales}
	if err = document.WriteAtomic(ed.Docs.Abs(req.Path), raw); err != nil {
		t.Fatal(err)
	}
	d, err := ed.Docs.OpenAsset(req)
	if err != nil {
		t.Fatal(err)
	}
	initial := bytes.Clone(v.doc.Source.Code.Bytes())
	find := func(s string) {
		t.Helper()
		v.selected, v.search = "start", s
		v.findNext()
		if v.selected != "answer" {
			t.Fatal(s, v.selected, v.editErr, v.lines.issue)
		}
	}
	find("ЛУШАТЬ")
	find("LISTEN")
	if !v.reveal("yes") || v.selected != "answer" || v.reveal("ghost") {
		t.Fatal("option link")
	}
	if err = d.Binding.ApplySource(d.Source.Code.Rev(), bytes.Replace(raw, []byte("Слушать"), []byte("Подключить"), 1)); err != nil {
		t.Fatal(err)
	}
	find("подключить")
	if v.lines.translated("dialogue.accept", "ru") != "Подключить" {
		t.Fatal("dirty translation not shown")
	}
	if err = d.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	find("слушать")
	if v.lines.match("answer", "подключить") || v.doc.Dirty() || !bytes.Equal(initial, v.doc.Source.Code.Bytes()) {
		t.Fatal("stale language or mutated dialogue")
	}
}
