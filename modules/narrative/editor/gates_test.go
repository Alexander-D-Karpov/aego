package editor

import (
	"bytes"
	"testing"

	"aego/format/aetext"
	"aego/format/dialogue"
)

func TestNestedConditionEdits(t *testing.T) {
	v, other := graphDocuments(t)
	set := func(test aetext.Value) {
		t.Helper()
		if err := v.setGuard("yes", "enabled", test, false); err != nil {
			t.Fatal(err)
		}
		v.refresh()
	}
	check := func(view *graphView, want bool) {
		t.Helper()
		r, _, err := view.graph.Replay(dialogue.Trial{Entry: "start"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if option, ok := r.Offer(0); !ok || option.Enabled != want {
			t.Fatal(option, ok)
		}
	}
	visited := firstTest(nil, "start")
	never := changeKind(visited, "not", nil, "")
	guard := predicate("all", aetext.List(visited, never))
	set(guard)
	check(v, false)
	snapshot := bytes.Clone(v.doc.Source.Code.Bytes())
	set(changeKind(guard, "any", nil, ""))
	check(v, true)
	if err := v.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if !bytes.Equal(snapshot, v.doc.Source.Code.Bytes()) {
		t.Fatal("lost operands on undo")
	}
	check(v, false)
	for range 14 {
		guard = predicate("not", guard)
	}
	if err := v.setGuard("yes", "enabled", guard, false); err == nil || !bytes.Equal(snapshot, v.doc.Source.Code.Bytes()) || v.rev != v.doc.Source.Code.Rev() {
		t.Fatal("invalid nesting committed", err)
	}
	v.selectCard("start", false)
	v.selectCard("answer", true)
	clip := v.copySelection()
	ids, err := other.paste(clip, "leave")
	if err != nil {
		t.Fatal(err)
	}
	other.refresh()
	test, _ := other.parsed.Blocks[other.index[ids["answer"]]].Blocks[0].Field("enabled")
	terms := test.Obj[0].Value.List
	if terms[0].Obj[0].Value.Str != ids["start"] || terms[1].Obj[0].Value.Obj[0].Value.Str != ids["start"] {
		t.Fatal("copied conditions still reference original entry", aetext.FormatValue(test))
	}
	check(v, false)
	if err := other.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	other.refresh()
	check(other, true)
}
