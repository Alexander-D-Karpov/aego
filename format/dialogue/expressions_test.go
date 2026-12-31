package dialogue

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/mediatime"
)

func TestExpressionBoundaries(t *testing.T) {
	text := withCast(t)
	add := func(source, marks string) (*Document, error) {
		return Parse([]byte(strings.Replace(source, `text="radio.hail"`, "expressions="+marks+` text="radio.hail"`, 1)), "cast")
	}
	const marks = `[{at=50 emotion="neutral"},{at=60 emotion="alert"},{at=90 emotion="missing"}]`
	doc, err := add(text, marks)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := Decode(doc.Binary(), "cast")
	if err != nil || len(graph.Warnings()) != 1 {
		t.Fatal(err)
	}
	base, err := Parse([]byte(text), "cast")
	if err != nil || graph.LogicRevision() != base.Graph().LogicRevision() || graph.Revision() == base.Graph().Revision() {
		t.Fatal("presentation changed gameplay", err)
	}
	r, err := graph.Start("start", 7, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	ticket := r.Ticket()
	graph.Expressions("radio")[0].Emotion = "alert"
	for _, c := range []struct {
		at, local mediatime.Tick
		sprite    uint64
	}{{-1, 0, 2}, {0, 0, 2}, {49, 49, 2}, {50, 0, 4}, {59, 9, 4}, {60, 0, 2}, {90, 0, 4}, {280, 190, 4}, {62, 2, 2}} {
		p, local := r.SpeakerAt(c.at)
		if p.Portrait.Sprite.Lo != c.sprite || local != c.local || r.Ticket() != ticket {
			t.Fatalf("%+v got %+v @%d", c, p, local)
		}
	}
	for _, bad := range []string{`"x"`, `[{}]`, `[1]`, `[{at=0 emotion="neutral"}]`, `[{at=1 emotion="a" command="kill"}]`, `[{at=2 emotion="a"},{at=2 emotion="b"}]`, `[{at=2 emotion="a"},{at=1 emotion="b"}]`, "[" + strings.Repeat("0,", MaxExpressions) + "0]"} {
		if _, err = add(text, bad); err == nil {
			t.Error("accepted", bad)
		}
	}
	if _, err = add(string(fixture(t)), marks); err == nil {
		t.Fatal("anonymous speaker")
	}
}
