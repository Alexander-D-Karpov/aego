package editor

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
)

func TestExpressionCutUndoAndReassign(t *testing.T) {
	v, _ := graphDocuments(t)
	var first port
	ports(v.parsed.Blocks[0], func(_ *aetext.Node, p port) { first = p })
	if err := v.insert(first, "line", "radio.hail"); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	id := v.selected
	v.roleDialog(id, "")
	form := v.ed.TakeQuestions()[0]
	form.Submit([]string{"mira", "radio.operator", "left", form.Choices[3][0]})
	if v.editErr != nil {
		t.Fatal(v.editErr)
	}
	v.refresh()
	if err := v.setExpression(id, 0, "alert"); err == nil {
		t.Fatal("zero time")
	}
	if err := v.setExpression(id, 80, "neutral"); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if err := v.setExpression(id, 20, "up"); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if err := v.setExpression(id, 20, "neutral"); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if marks := v.graph.Expressions(id); len(marks) != 2 || marks[0].At != 20 || marks[1].At != 80 || len(v.graph.Warnings()) != 0 {
		t.Fatal(marks, v.graph.Warnings())
	}
	initial := bytes.Clone(v.doc.Source.Code.Bytes())
	if err := v.setExpression(id, 80, ""); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if len(v.graph.Expressions(id)) != 1 {
		t.Fatal("unchanged")
	}
	if err := v.doc.Binding.Undo(); err != nil || !bytes.Equal(v.doc.Source.Code.Bytes(), initial) {
		t.Fatal("undo", err)
	}
	v.refresh()
	if err := v.assign(id, "", ""); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	if len(v.graph.Expressions(id)) != 0 {
		t.Fatal("orphaned markers")
	}
}
