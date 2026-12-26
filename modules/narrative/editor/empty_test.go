package editor

import (
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
)

func TestEmptyGraphToBothReplies(t *testing.T) {
	v, _ := graphDocuments(t)
	_, templates := presets()
	if err := v.doc.Binding.ApplySource(v.rev, []byte(templates[0])); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if len(v.cards) != 2 || v.cards[0].kind != "entry" {
		t.Fatal("expected the entry and its exit")
	}
	insert := func(id string, order int, kind, key string) string {
		t.Helper()
		var options []port
		ports(v.parsed.Blocks[v.index[id]], func(_ *aetext.Node, p port) { options = append(options, p) })
		if err := v.insert(options[order], kind, key); err != nil {
			t.Fatal(err)
		}
		v.refresh()
		return v.selected
	}
	line := insert(v.cards[0].id, 0, "line", "radio.hail")
	v.roleDialog(line, "")
	form := v.ed.TakeQuestions()[0]
	form.Submit([]string{"mira", "radio.operator", "left", form.Choices[3][0]})
	if v.editErr != nil {
		t.Fatal(v.editErr)
	}
	v.refresh()
	choice := insert(line, 0, "choice", "radio.reply")
	insert(choice, 1, "end", "accepted")
	docs := v.ed.Docs
	req := document.AssetRequest{Asset: v.doc.Asset, Kind: asset.ArtDialogue, Path: v.doc.Path}
	if err := docs.SaveAsset(v.doc); err != nil {
		t.Fatal(err)
	}
	if err := docs.CloseAsset(req.Asset, false); err != nil {
		t.Fatal(err)
	}
	d, err := docs.OpenAsset(req)
	if err != nil {
		t.Fatal(err)
	}
	src, err := dialogue.Parse(d.Source.Code.Bytes(), d.Path)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := dialogue.Decode(src.Binary(), d.Path)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"accepted", "done"} {
		r, err := graph.Start("start", int64(i+1), 1, 0)
		if err != nil || r.Node() != line || r.CurrentLine().SpeakerID != "mira" {
			t.Fatal("opening", err)
		}
		if err = r.Advance(r.Ticket()); err != nil || r.Node() != choice || r.Count() != 2 {
			t.Fatal("choice", err)
		}
		opt, ok := r.Offer(i)
		if !ok || !opt.Enabled {
			t.Fatal(opt)
		}
		if err = r.Choose(r.Ticket(), opt.ID); err != nil || r.Result() != want {
			t.Fatal(want, r.Result(), err)
		}
	}
}
