package watch

import (
	"errors"
	"strings"
	"testing"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
)

type suspendedHost struct {
	context.ScriptHost
	value string
}

func (s *suspendedHost) FrameWatch(expr string) (string, error) {
	if s.value == "" || expr != "dt > 0" {
		return "", errors.New("number is out of scope")
	}
	return s.value, nil
}

func TestPinFrameFollowsSelectionWithoutPausingWorld(t *testing.T) {
	w := new(engine.World)
	host := &suspendedHost{value: "true"}
	p := New(Deps{World: func() *engine.World { return w }, Scripts: func() context.ScriptHost { return host }})
	p.PinFrame(" dt > 0 ")
	p.PinFrame("dt > 0")
	p.PinFrame(strings.Repeat("x", 257))
	if len(p.rows) != 1 || p.Exprs()[0] != "$dt > 0" {
		t.Fatal(p.Exprs())
	}
	p.SetExprs(p.Exprs())
	for _, v := range []string{"true", "false", "", "true"} {
		// A scenario has a debugger session even though it owns a separate world.
		if v == "" {
			p.d.World = nil
		}
		host.value = v
		p.refresh()
		row := p.rows[0]
		if row.op != "" || row.text != v || (row.err != "") != (v == "") {
			t.Fatalf("frame %q: %+v", v, row)
		}
		if _, hit := p.Check(); hit {
			t.Fatal("frame watch triggered a world pause")
		}
	}
}

func TestWatchExactThresholds(t *testing.T) {
	v := schema.Value{Kind: schema.KindInt64, I: 9007199254740993}
	for op, want := range map[string]bool{"==": false, "!=": true, ">=": true, "<=": false, ">": true, "<": false} {
		r := parse("Player.State.Seed " + op + " 9007199254740992")
		setValue(&r, v, -1)
		if r.text != "9007199254740993" || r.matches() != want {
			t.Fatal(op, r)
		}
	}
	p := New(Deps{})
	for _, limit := range []string{"NaN", "-Inf", "3x"} {
		r := parse("time.Scale >= " + limit)
		for range 2 {
			p.eval(&r, new(engine.World))
			if r.err == "" || r.matches() {
				t.Fatal(limit, r)
			}
		}
	}
}
