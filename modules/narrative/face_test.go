package narrative

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/scene"
)

func TestPortraitChangeOnAnswerAndDisconnect(t *testing.T) {
	d, err := dialogue.Parse([]byte(`dialogue version=1 {
	speakers=[{id="pilot" name="radio.pilot" position="right" mirror=true portraits=[
		{emotion="neutral" sprite=asset("15000000000000000000000000000001")},
		{emotion="wait" sprite=asset("15000000000000000000000000000002")}
	]}]
	entry id="e" {name="start" next={id="enter" to="a"}}
	line id="a"{text="radio.hail" speaker="pilot" emotion="unknown" next={id="next" to="reply"}}
	choice id="reply" {speaker="pilot" emotion="wait" fallback={id="skip" to="stop"}
	 option id="yes" {text="radio.yes" next={id="agree" to="stop"}}
	}
	end id="stop" {result="ok"}
}`), "pilot")
	if err != nil || len(d.Graph().Warnings()) != 1 {
		t.Fatal(err)
	}
	w := engine.NewWorld("cast")
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), nil, scene.Options{})
	owner := sc.CreateWithID(sc.Root(), "pilot", ids.NodeID{Lo: 6})
	sc.Flush()
	sc.UpdateTransforms()
	s := &Service{sc: sc, world: w, runs: 1, tokens: 1}
	r, err := d.Graph().Start("start", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	s.sessions[0] = session{owner: owner, run: r, graph: d.Graph(), token: 1}
	check := func(p int, slot string, n uint64) {
		t.Helper()
		f, ok := s.Portrait(sc.ID(owner), p, slot, false)
		if ok != (n != 0) || f.Sprite.Lo != n || ok && !f.Mirror {
			t.Fatal(p, slot, f, ok)
		}
	}
	check(-1, "active", 1)
	check(0, "left", 0)
	check(0, "right", 1)
	if err := r.Advance(r.Ticket()); err != nil {
		t.Fatal(err)
	}
	check(-1, "right", 2)
	if !s.Transfer(owner, 1, 1, 0, 1) {
		t.Fatal("transfer")
	}
	check(0, "active", 0)
	check(1, "active", 2)
	if !s.respond(&s.sessions[1], 2, 1, "choose", "yes", true) {
		t.Fatal("answer")
	}
	check(-1, "active", 0)
}
