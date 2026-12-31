package editor

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
)

func TestSpeakerEditCopyAndHistory(t *testing.T) {
	v, other := graphDocuments(t)
	var first port
	ports(v.parsed.Blocks[0], func(_ *aetext.Node, p port) { first = p })
	if err := v.insert(first, "line", "radio.hail"); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	id := v.selected
	baseline := bytes.Clone(v.doc.Source.Code.Bytes())
	edit := func(from, to, key string) {
		t.Helper()
		v.roleDialog(id, from)
		q := v.ed.TakeQuestions()
		if len(q) != 1 {
			t.Fatalf("role form missing for %q", from)
		}
		q[0].Submit([]string{to, key, "right", q[0].Choices[3][1]})
		if v.editErr != nil {
			t.Fatal(v.editErr)
		}
		v.refresh()
	}
	edit("", "mira", "radio.operator")
	if err := v.doc.Binding.Undo(); err != nil || !bytes.Equal(baseline, v.doc.Source.Code.Bytes()) {
		t.Fatal("role and line undo", err)
	}
	if err := v.doc.Binding.Redo(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	edit("mira", "operator", "radio.operator")
	if !v.reveal("operator") || v.selected != id {
		t.Fatal("line no longer references speaker")
	}
	r, err := v.graph.Start("start", 1, 1, 0)
	if err != nil || r.CurrentLine().SpeakerID != "operator" || !r.CurrentLine().Mirror {
		t.Fatal("speaker was not assigned", err)
	}
	copied := v.copySelection()
	mapped, err := other.paste(copied, "answer")
	if err != nil {
		t.Fatal(err)
	}
	other.refresh()
	if !other.reveal("operator") || other.selected != mapped[id] {
		t.Fatal("missing copied role")
	}
	edit("operator", "operator", "radio.dispatch")
	snap := bytes.Clone(other.doc.Source.Code.Bytes())
	if _, err := other.paste(v.copySelection(), "answer"); err == nil || !bytes.Equal(snap, other.doc.Source.Code.Bytes()) {
		t.Fatal("overwrote a role of the same name")
	}
	v.roleDialog(id, "operator")
	q := v.ed.TakeQuestions()[0]
	if err = v.assign(id, "", ""); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	q.Submit([]string{"mira", "radio.operator", "left", ""})
	if v.editErr == nil {
		t.Fatal("stale role change")
	}
}
