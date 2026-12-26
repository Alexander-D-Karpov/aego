package editor

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
)

func TestEditRewardInGraph(t *testing.T) {
	v, _ := graphDocuments(t)
	if err := v.doc.Binding.ApplySource(v.rev, []byte(greeting)); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	for _, d := range []aetext.Value{
		declaration("price", "int", "parameter", ""),
		declaration("awarded", "bool", "global", ""),
		declaration("coins", "int", "global", ""),
		declaration("result", "enum", "session", "win, lose"),
		declaration("contact", "ref", "player", ""),
	} {
		if err := v.addVariable(d); err != nil {
			t.Fatal(err)
		}
		v.refresh()
	}
	checkInvalid := func(apply func() error) {
		t.Helper()
		before := bytes.Clone(v.doc.Source.Code.Bytes())
		if err := apply(); err == nil || v.rev != v.doc.Source.Code.Rev() || !bytes.Equal(before, v.doc.Source.Code.Bytes()) {
			t.Fatal("invalid change committed", err)
		}
	}
	checkInvalid(func() error { return v.addVariable(declaration("coins", "float", "local", "")) })
	checkInvalid(func() error { return v.addVariable(declaration("result2", "enum", "player", "win,win")) })
	all := variables(v.parsed)
	if valid := destinations(all, "add"); len(valid) != 1 || stringValue(valid[0], "name") != "coins" || compatible(all[1], all[0]) || !compatible(all[2], all[0]) {
		t.Fatal("incorrect assignment options")
	}
	if err := v.modifyVariable(2, aetext.Int(7), false); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	var next port
	ports(v.parsed.Blocks[0], func(_ *aetext.Node, p port) { next = p })
	if err := v.insert(next, "add", ""); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	id := v.selected
	checkInvalid(func() error { return v.modifyVariable(2, aetext.Value{}, true) })
	check := func(want int64) {
		t.Helper()
		r, _, err := v.graph.Replay(dialogue.Trial{Entry: "start"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := r.Value("coins")
		if err != nil || got.Int != want {
			t.Fatal(got, err)
		}
	}
	check(8)
	if err := v.edit(id, func(n *aetext.Node) { n.SetField("value", aetext.Int(5)) }); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	check(12)
	if err := v.doc.Binding.Undo(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	check(8)
	if err := v.doc.Binding.Redo(); err != nil {
		t.Fatal(err)
	}
	v.refresh()
	check(12)
}
