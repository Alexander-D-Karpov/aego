package dialogue

import (
	"strings"
	"testing"
)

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
