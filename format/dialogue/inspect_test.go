package dialogue

import (
	"reflect"
	"slices"
	"testing"
)

func TestInspectDecisionsAndFrames(t *testing.T) {
	g := program(t, exchange)
	trial := Trial{Entry: "main"}
	steps := []RouteStep{{Node: "ask", Edge: "pay", Option: "buy"}, {Node: "confirm", Edge: "e7", Event: "debit"}, {Node: "timer", Edge: "e12"}}
	r, n, p, err := g.Inspect(trial, steps)
	if err != nil || r.trace != nil || p.Truncated || n != 3 || r.Result() != "done" {
		t.Fatal(n, p, err)
	}
	ordinary, _, err := g.Replay(trial, steps)
	if err != nil || !reflect.DeepEqual(ordinary.Snapshot(), r.Snapshot()) {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, s := range p.Visits {
		seen[s.Node]++
		switch s.Node {
		case "count":
			if s.Depth != 1 || s.Decision != 1 || len(s.Changes) != 1 || s.Changes[0].Name != "fuses" || s.Changes[0].Before.Int != 2 || s.Changes[0].After.Int != 1 {
				t.Fatal(s)
			}
		case "confirm":
			if s.Depth != 2 || s.Edge != "e7" {
				t.Fatal(s)
			}
		case "after":
			if s.Edge != "e9" || !slices.Contains(s.Conditions, "after=true") {
				t.Fatal(s)
			}
		case "verify":
			if s.Edge != "e11" || len(s.Conditions) != 1 {
				t.Fatal(s)
			}
		case "back":
			if len(s.Changes) < 1 {
				t.Fatal(s)
			}
		}
	}
	if seen["back"] != 2 || seen["after"] != 1 || seen["count"] != 1 || seen["confirm"] != 1 || seen["verify"] != 1 {
		t.Fatal(seen)
	}
	steps[1].Edge = "gone"
	r, n, p, err = g.Inspect(trial, steps)
	if err == nil || n != 1 || r.Node() != "confirm" || p.current().Node != "confirm" || r.trace != nil {
		t.Fatal(n, p, err)
	}
	if err = r.Signal(r.Ticket(), "debit"); err != nil || p.current().Edge != "" {
		t.Fatal(p.current(), err)
	}
}

func TestInspectContextAndLimits(t *testing.T) {
	g := program(t, exchange)
	for _, from := range []string{"gone", "back"} {
		if _, _, _, err := g.Inspect(Trial{Entry: "main", From: from}, nil); err == nil {
			t.Fatal(from)
		}
	}
	r, _, p, err := g.Inspect(Trial{Entry: "main", From: "timer"}, nil)
	if err != nil || r.Node() != "timer" || len(p.Visits) != 1 || r.Snapshot().Remaining != 1 {
		t.Fatal(p, err)
	}
	p.details = MaxNodes * 2
	(&trace{record: p}).test("extra")
	if !p.Truncated || len(p.Visits[0].Conditions) > 0 {
		t.Fatal(p)
	}
}
