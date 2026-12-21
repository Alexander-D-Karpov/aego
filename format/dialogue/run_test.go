package dialogue

import (
	"slices"
	"strings"
	"testing"
)

func TestVisitBuffersArePrivateUntilCommit(t *testing.T) {
	doc, err := Parse([]byte(`dialogue version=1 {
        entry id="entry" {name="start" next={id="go" to="ask"}}
        choice id="ask" {fallback={id="none" to="done"}
            option id="again" {text="crew.repeat" next={id="back" to="ask"}}
            option id="end" {text="crew.stop" next={id="leave" to="done"}}
            option id="error" {text="crew.err" once=true next={id="break" to="cycle"}}
        }
        branch id="cycle" {if={visited="cycle"} next={id="spin" to="cycle"} otherwise={id="exit" to="done"}}
        end id="done" { result="sent" }
    }`), "crew")
	if err != nil {
		t.Fatal(err)
	}
	r, err := doc.Graph().Start("start", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	next := func() {
		if err := r.Choose(r.Ticket(), "again"); err != nil {
			t.Fatal(err)
		}
	}
	for range MaxHistory + 4 {
		next()
	}
	if a := testing.AllocsPerRun(100, next); a != 0 {
		t.Fatalf("%g allocs/repeated choice", a)
	}
	saved := r.Snapshot()
	peer := r.Fork()
	if err := peer.Choose(peer.Ticket(), "end"); err != nil || !peer.Done() {
		t.Fatal("fork", err)
	}
	if err := r.Choose(r.Ticket(), "error"); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatal("cycle", err)
	}
	failed := r.Snapshot()
	if len(failed.Used) != 0 || !slices.Equal(failed.History, saved.History) || !slices.Equal(failed.Visited, []string{"ask", "entry"}) {
		t.Fatal("failed step leaked a write", failed)
	}
	if !slices.Equal(peer.Snapshot().Visited, []string{"ask", "done", "entry"}) {
		t.Fatal("fork lost progress")
	}
	restored, err := doc.Graph().Restore(saved, 2)
	if err != nil || restored.Count() != 3 {
		t.Fatal("restore", err)
	}
	saved.Visited[0] = "invalid"
	if !slices.Equal(restored.Snapshot().Visited, []string{"ask", "entry"}) {
		t.Fatal("restored visited names borrowed caller storage")
	}
}

func TestOffersSurviveSave(t *testing.T) {
	d, err := Parse(fixture(t), "relay")
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Graph().Start("start", 1, 1, 2)
	if err != nil || r.Phase() != Line || r.Text() != "radio.hail" {
		t.Fatal("start", err)
	}
	first := r.Ticket()
	if r.Advance(first) != nil || r.Advance(first) != ErrStale || r.Count() != 2 {
		t.Fatal("double advance")
	}
	s := r.Snapshot()
	original := r.Ticket()
	p, err := Decode(d.Binary(), "stored")
	if err != nil {
		t.Fatal(err)
	}
	restored, err := p.Restore(s, 2)
	if err != nil {
		t.Fatal(err)
	}
	choice, ok := restored.Offer(0)
	if !ok || choice.Text != "radio.connect" {
		t.Fatal(choice)
	}
	if restored.Choose(original, choice.ID) != ErrStale {
		t.Fatal("late answer")
	}
	tick := restored.Ticket()
	wrong := tick
	wrong.Player = 1
	if restored.Choose(wrong, choice.ID) != ErrStale || restored.Choose(tick, "unknown") != ErrOption {
		t.Fatal("bad response")
	}
	if restored.Choose(tick, choice.ID) != nil || restored.Choose(tick, "silent") != ErrStale {
		t.Fatal("double choice")
	}
	if name, arg := restored.Command(); name != "relay" || arg != "operator" {
		t.Fatal("command", name, arg)
	}
	copy := restored.Snapshot()
	if len(copy.Used) != 1 || copy.Used[0] != choice.ID {
		t.Fatal(copy)
	}
	copy.Used[0] = "broken"
	if _, err = p.Restore(copy, 3); err == nil || restored.Snapshot().Used[0] != choice.ID {
		t.Fatal("alias")
	}
	for _, success := range []bool{true, false} {
		again, err := p.Restore(restored.Snapshot(), 3)
		if err != nil {
			t.Fatal(err)
		}
		token := again.Ticket()
		if again.Resolve(token, success) != nil || again.Resolve(token, true) != ErrStale || again.Cancel(token) != ErrStale || !again.Done() || success != (again.Result() == "delivered") {
			t.Fatal(again.Snapshot())
		}
	}
	if r.Choose(original, "silent") != nil || r.Result() != "offline" {
		t.Fatal("second branch")
	}
}

func TestOneTimeAndCancel(t *testing.T) {
	src := strings.Replace(string(fixture(t)), "to=\"relay\"", "to=\"reply\"", 1)
	src = strings.Replace(src, "text=\"radio.ignore\"", "text=\"radio.ignore\" once=true", 1)
	src = strings.Replace(src, "id=\"mute\" to=\"quiet\"", "id=\"mute\" to=\"reply\"", 1)
	d, err := Parse([]byte(src), "loop")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := d.Graph().Start("start", 1, 1, 0)
	if err = r.Advance(r.Ticket()); err != nil {
		t.Fatal(err)
	}
	if r.Choose(r.Ticket(), "silent") != nil || r.Count() != 1 || r.Choose(r.Ticket(), "silent") != ErrOption {
		t.Fatal("one-time")
	}
	saved := r.Snapshot()
	old := r.Ticket()
	if r.Cancel(old) != nil || r.Choose(old, "9007199254740993") != ErrStale || r.Count() != 0 {
		t.Fatal("cancel")
	}
	r, err = d.Graph().Restore(saved, 2)
	if err != nil || r.Count() != 1 || r.Choose(r.Ticket(), "9007199254740993") != nil || r.Result() != "offline" {
		t.Fatal("exhausted fallback", err)
	}
}
