package narrative

import (
	"testing"

	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/scene"
)

func TestCaptionSeekWithoutAudio(t *testing.T) {
	d, err := dialogue.Parse([]byte(`dialogue version=1 {
 speakers=[{id="mira" name="station.name"}]
 entry id="a" {name="start" next={id="offer" to="b"}}
 line id="b" {text="station.go" speaker="mira" captions=[
   {id="voice" key="station.go" start=0 end=2352000},
   {id="bell" key="station.bell" start=1176000 end=3528000 region="top" sound=true},
   {id="next" key="station.go" start=2352000 end=3528000}
 ] next={id="done" to="c"}}
 end id="c" {result="left"}
}`), "radio")
	if err != nil {
		t.Fatal(err)
	}
	graph, err := dialogue.Decode(d.Binary(), "radio")
	if err != nil {
		t.Fatal(err)
	}
	run, err := graph.Start("start", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), nil, scene.Options{})
	owner := sc.Create(sc.Root(), "Pilot")
	sc.Flush()
	sc.UpdateTransforms()
	s := &Service{sc: sc, world: engine.NewWorld("radio"), module: New(), runs: 1, tokens: 1}
	s.sessions[0] = session{owner: owner, graph: graph, run: run, token: 1}
	expect := func(player int, speech, sound string) {
		t.Helper()
		a, ok := s.CurrentCaption(player, false)
		b, yes := s.CurrentCaption(player, true)
		if ok != (speech != "") || a.ID != speech || yes != (sound != "") || b.ID != sound || yes && (!b.Sound || b.SpeakerKey != "") || ok && (a.Sound || a.SpeakerKey != "station.name") {
			t.Fatal(a, b)
		}
	}
	expect(0, "voice", "")
	s.publish()
	expect(0, "voice", "bell")
	snap := s.Capture(nil)
	for range 120 {
		expect(0, "voice", "bell")
	}
	s.publish()
	expect(0, "next", "bell")
	s.publish()
	expect(0, "", "")
	s.Restore(snap)
	expect(0, "voice", "bell")
	if !s.Transfer(owner, 1, 1, 0, 1) {
		t.Fatal("transfer")
	}
	expect(0, "", "")
	expect(1, "voice", "bell")
	if !s.respond(&s.sessions[1], 2, 1, "advance", "", true) || s.HasCaptions() {
		t.Fatal("line did not end")
	}
	expect(1, "", "")
}
