package dialogue

import (
	"slices"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
)

func TestHistoryFollowsCommittedChoices(t *testing.T) {
	d, err := Parse(fixture(t), "relay")
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Graph().Start("start", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	first := r.Ticket()
	if r.Advance(first) != nil || r.Choose(r.Ticket(), "missing") != ErrOption || r.HistoryCount() != 1 {
		t.Fatal(r.Snapshot())
	}
	k := r.Fork()
	id := "9007199254740993"
	if err := r.Choose(r.Ticket(), id); err != nil {
		t.Fatal(err)
	}
	before := r.Snapshot()
	if !slices.Equal(before.History, []Turn{{Node: "radio"}, {Node: "reply", Answer: id}}) || k.HistoryCount() != 1 {
		t.Fatal(before)
	}
	cursor := before.Cursor()
	before.History[0] = Turn{}
	if err := before.ReadCursor(cursor); err != nil {
		t.Fatal(err)
	}
	rr, err := d.Graph().Restore(before, 2)
	if err != nil {
		t.Fatal(err)
	}
	ticket := rr.Ticket()
	for range 8 {
		if _, _, _, yes := rr.History(-1); yes {
			t.Fatal("negative index")
		}
		if _, _, _, yes := rr.History(2); yes {
			t.Fatal("index past end")
		}
		if turn, name, key, ok := rr.History(1); !ok || turn.Answer != id || name != "" || key != "radio.connect" {
			t.Fatal(turn, name, key)
		}
	}
	if rr.Ticket() != ticket || rr.Phase() != Command || rr.HistoryCount() != 2 {
		t.Fatal("reading history progressed the command")
	}
	before.History[1].Answer = "invalid"
	if _, err := d.Graph().Restore(before, 3); err == nil {
		t.Fatal("invalid record")
	}
	if rr.Resolve(ticket, true) != nil || rr.HistoryCount() != 2 {
		t.Fatal("resolve changed transcript")
	}
	for i := range cursor.Obj {
		if cursor.Obj[i].Name == "history" {
			cursor.Obj[i].Value = aetext.List(aetext.Int(4))
		}
	}
	if err := before.ReadCursor(cursor); err == nil || before.History[1].Answer != "invalid" {
		t.Fatal("malformed history changed the cursor")
	}
}

func TestHistoryWindow(t *testing.T) {
	d, err := Parse([]byte(`dialogue version=1 {
	speakers=[{id="op" name="radio.operator"}]
	entry id="dial" {name="start" next={id="first" to="ping"}}
	line id="ping" {speaker="op" text="radio.hail" next={id="ask" to="again"}}
	choice id="again" {fallback={id="quit" to="end"}
	 option id="repeat" {text="radio.again" next={id="repeatcall" to="ping"}}
	 option id="stop" {text="radio.stop" next={id="finish" to="end"}}
	}
	end id="end" {result="done"}
}`), "loop")
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Graph().Start("start", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	for range MaxHistory + 3 {
		if r.Advance(r.Ticket()) != nil || r.Choose(r.Ticket(), "repeat") != nil {
			t.Fatal(r.Snapshot())
		}
	}
	if r.HistoryCount() != MaxHistory {
		t.Fatal(r.HistoryCount())
	}
	if tr, _, _, ok := r.History(0); !ok || tr.Answer != "repeat" {
		t.Fatal(tr)
	}
	if tr, name, key, ok := r.History(MaxHistory - 1); !ok || tr.Node != "ping" || name != "radio.operator" || key != "radio.hail" {
		t.Fatal(tr, name, key)
	}
	if _, err := d.Graph().Restore(r.Snapshot(), 2); err != nil {
		t.Fatal(err)
	}
}
