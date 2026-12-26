package editor

import (
	"testing"

	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
)

func TestInsertCallSwitchAndAwait(t *testing.T) {
	v, _ := graphDocuments(t)
	apply := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		v.refresh()
		if v.issue != nil {
			t.Fatal(v.issue)
		}
	}
	apply(v.addVariable(declaration("count", "int", "parameter", "")))
	apply(v.addVariable(declaration("flag", "bool", "session", "")))
	insert := func(owner, kind string) string {
		t.Helper()
		var portsHere []port
		ports(v.parsed.Blocks[v.index[owner]], func(_ *aetext.Node, p port) { portsHere = append(portsHere, p) })
		apply(v.insert(portsHere[0], kind, "radio.line"))
		return v.selected
	}
	before := string(v.doc.Source.Code.Bytes())
	caller := insert("start", "call")
	callee := stringValue(v.parsed.Blocks[v.index[caller]], "entry")
	apply(v.doc.Binding.Undo())
	if string(v.doc.Source.Code.Bytes()) != before {
		t.Fatal("extra nodes after undo")
	}
	apply(v.doc.Binding.Redo())
	apply(v.edit(caller, func(b *aetext.Node) { setArg(b, "count", aetext.Int(7)) }))
	await := insert(callee, "wait")
	apply(v.edit(await, func(b *aetext.Node) { setDeadline(b, 5, "resume"); b.SetField("receive", aetext.String("flag")) }))
	arms := insert("start", "switch")
	apply(v.edit(arms, func(b *aetext.Node) {
		b.SetField("var", aetext.String("flag"))
		b.Blocks[0].SetField("value", aetext.Bool(true))
		d := variables(v.parsed)[1]
		other, ok := caseLiteral(d, b)
		if !ok || other.Bool {
			t.Fatal("missing false")
		}
		b.Blocks = append(b.Blocks, caseNode(other, caller))
		if _, ok := caseLiteral(d, b); ok {
			t.Fatal("duplicate bool")
		}
	}))
	trial := dialogue.Trial{Entry: "start"}
	r, _, err := v.graph.Replay(trial, nil)
	if err != nil || r.Event() != "resume" || len(r.Snapshot().Stack) != 1 {
		t.Fatal(err)
	}
	if val, err := r.Value("count"); err != nil || val.Int != 7 {
		t.Fatal(err, val)
	}
	steps := r.Routes()
	if len(steps) != 3 || steps[1].Payload != "true" {
		t.Fatal(steps)
	}
	r, _, err = v.graph.Replay(trial, steps[1:2])
	if err != nil || r.Node() != "answer" || len(r.Snapshot().Stack) != 0 {
		t.Fatal(err)
	}
	if val, err := r.Value("count"); err != nil || val.Int != 0 {
		t.Fatal(err, val)
	}
	apply(v.edit(await, func(b *aetext.Node) { setDeadline(b, 1, "") }))
	if _, _, err := v.graph.Replay(trial, steps[1:2]); err == nil {
		t.Fatal("accepted stale event")
	}
	apply(v.edit("answer", func(b *aetext.Node) { setDeadline(b, 1, "") }))
	r, _, err = v.graph.Replay(trial, nil)
	if err != nil || r.Event() != "" || r.Snapshot().Remaining != 1 {
		t.Fatal(err)
	}
	if err = r.Tick(r.Ticket()); err != nil || r.Node() != "answer" {
		t.Fatal(err)
	}
	if err = r.Tick(r.Ticket()); err != nil || r.Node() != "leave" {
		t.Fatal(err)
	}
	rev := v.doc.Source.Code.Rev()
	if err := v.edit("answer", func(b *aetext.Node) { setDeadline(b, -2, "") }); err == nil || rev != v.doc.Source.Code.Rev() {
		t.Fatal("bad deadline damaged document")
	}
}
