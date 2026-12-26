package editor

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/format/aetext"
)

func TestLiveStoryWaitLinks(t *testing.T) {
	film := openTimeline(t, firstSequence)
	docs := film.ed.Docs
	graph := document.AssetRequest{Asset: ids.NewAssetID(), Path: "assets/launch.aedialogue", Kind: asset.ArtDialogue}
	src := fmt.Sprintf(`dialogue version=1 {
 entry id="arrival" {name="renamed" next={id="welcome" to="launch"}}
 action id="launch" {command="film" sequence=asset("%s") next={id="open" to="exit"} failed={id="fail" to="exit"}}
 entry id="info" {name="status" next={id="show" to="exit"}}
 end id="exit" {result="ready"}
}`, film.doc.Asset.String())
	if err := document.WriteAtomic(docs.Abs(graph.Path), []byte(src)); err != nil {
		t.Fatal(err)
	}
	doc, err := docs.OpenAsset(graph)
	if err != nil {
		t.Fatal(err)
	}
	g := &graphView{doc: doc, ed: film.ed}
	check := func(cycle bool) {
		t.Helper()
		g.refresh()
		film.refresh()
		if g.issue != nil || film.issue != nil {
			t.Fatal(g.issue, film.issue)
		}
		for _, err := range []error{g.linkErr, film.linkErr} {
			if (err != nil) != cycle || err != nil && (!strings.Contains(err.Error(), "Focus") || !strings.Contains(err.Error(), "launch")) {
				t.Fatalf("want cycle %t: %v", cycle, err)
			}
		}
	}
	check(false)
	if err := film.write(film.rev, func(root *aetext.Node) error {
		m := findTimelineNode(root, "Focus")
		m.SetField("kind", aetext.String("request"))
		m.SetField("target", aetext.String("arrival"))
		setWait(m, "dialogue", doc.Asset.String())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check(true)
	if !film.doc.Dirty() || doc.Dirty() {
		t.Fatal("wrong document dirty")
	}
	if err := g.edit("launch", func(n *aetext.Node) { setWait(n, "sequence", "") }); err != nil {
		t.Fatal(err)
	}
	check(false)
	if err := doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	film.drag = &clipGesture{rev: film.rev, kind: "move"}
	check(true)
	if film.drag != nil {
		t.Fatal("drag survived a changed dialogue dependency")
	}
	film.markerDialog("Focus")
	qs := film.ed.TakeQuestions()
	if len(qs) != 1 {
		t.Fatal("edit request")
	}
	values := slices.Clone(qs[0].Values)
	if len(values) != 13 || values[11] != doc.Asset.String() {
		t.Fatal(values)
	}
	values[4] = "info"
	qs[0].Submit(values)
	if film.editErr != nil {
		t.Fatal(film.editErr)
	}
	check(false)
	if err := film.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	check(true)
	if err := film.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	check(false)
}
