package narrative

import (
	"reflect"
	"testing"

	"go.akarpov.ru/aego/contracts/localization"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/contracts/voiceover"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
)

type checkpointLanguage struct{}

func (checkpointLanguage) Language() string { return "en" }
func (checkpointLanguage) LanguageAt(i int) string {
	if i == 0 {
		return "en"
	}
	return ""
}
func (checkpointLanguage) Phrase(key string) (string, string) { return key, "en" }

func TestDialogueCheckpointAcrossCall(t *testing.T) {
	doc, err := dialogue.Parse([]byte(`dialogue version=1 {
 entry id="main" {name="start" next={id="hello" to="invoke"}}
 call id="invoke" {entry="remote" next={id="after" to="done"}}
 entry id="remote" {name="connect" next={id="connectLine" to="message"}}
 line id="message" {text="radio.connect"
 takes=[{id="tx" language="en" clip=asset("15a10000000000000000000000000005") revision=1 active=true}]
 next={id="ask" to="reply"}}
 choice id="reply" {fallback={id="empty" to="reject"} option id="accept" {text="radio.yes" next={id="acceptYes" to="pending"}}
 option id="decline" {text="radio.no" next={id="acceptNo" to="reject"}}}
 wait id="pending" {event="clear" ticks=60 timeout={id="refuse" to="reject"} next={id="allow" to="returning"}}
 return id="returning" {}
 end id="reject" {result="offline"}
 end id="done" {result="success"}
}`), "receiver")
	if err != nil {
		t.Fatal(err)
	}
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), &storyBank{graph: doc.Binary()}, scene.Options{})
	h := sc.CreateWithID(sc.Root(), "receiver", ids.NodeID{Lo: 1})
	sc.Flush()
	sc.UpdateTransforms()
	w := engine.NewWorld("radio")
	s := &Service{world: w, sc: sc, module: New()}
	w.SetService(ServiceID, s)
	w.SetService(persistence.ServiceID, &scriptFacts{})
	w.SetView(localization.ServiceID, checkpointLanguage{})
	log := new(voiceLog)
	w.SetView(voiceover.ServiceID, log)
	w.SetView(scriptevents.ServiceID, log)
	run, err := s.Start(h, ids.AssetID{Lo: 1}, "start", 0)
	if err != nil {
		t.Fatal(err)
	}
	tick := func(n int) {
		for range n {
			s.publish()
		}
	}
	prompt := func() Prompt {
		t.Helper()
		p, ok := s.Prompt(h, run)
		if !ok {
			t.Fatal("lost receiver")
		}
		return p
	}
	reload := func(phase string) int64 {
		t.Helper()
		before := prompt()
		x := s.lookup(h, run)
		state, elapsed := x.run.Snapshot(), x.lineTicks
		if before.Phase != phase || len(state.Stack) != 1 {
			t.Fatal(before, state)
		}
		sec := saveSection{}
		n := &aetext.Node{Head: "narrative"}
		if err := sec.Save(w, save.NewWriter(n, movieRefs{sc})); err != nil {
			t.Fatal(err)
		}
		if err := sec.Load(w, save.NewReader(n, movieRefs{sc})); err != nil {
			t.Fatal(err)
		}
		tick(1)
		after := prompt()
		if after.Token <= before.Token {
			t.Fatal("reused stale ticket")
		}
		x = s.lookup(h, run)
		before.Token = after.Token
		if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(state, x.run.Snapshot()) || x.lineTicks != elapsed || len(log.clips) != 1 || s.Voiced(0) {
			t.Fatalf("restore changed delivery or cursor: %+v -> %+v, %+v -> %+v, ticks %d -> %d, voices %v", before, after, state, x.run.Snapshot(), elapsed, x.lineTicks, log.clips)
		}
		return after.Token
	}
	tick(7)
	line := prompt()
	if !s.Voiced(0) || s.sessions[0].lineTicks != 6 {
		t.Fatal(line, s.sessions[0].lineTicks, log.clips)
	}
	newLine := reload("line")
	if s.Advance(h, run, line.Token, 0) || !s.Advance(h, run, newLine, 0) {
		t.Fatal("old line acknowledged")
	}
	tick(1)
	choice := reload("choice")
	if !s.Choose(h, run, choice, 0, "accept") || s.Choose(h, run, choice, 0, "accept") {
		t.Fatal("choice")
	}
	tick(14)
	wait := prompt()
	if left := s.sessions[0].run.Snapshot().Remaining; left != 47 {
		t.Fatal("remaining", left)
	}
	next := reload("wait")
	deliver := func(token int64) bool { return s.Deliver(h, run, token, 0, "clear", aetext.Value{}) }
	if deliver(wait.Token) || !deliver(next) || deliver(next) {
		t.Fatal("acknowledgement")
	}
	tick(64)
	if p := prompt(); p.Phase != "end" || p.Result != "success" || len(log.clips) != 1 {
		t.Fatal(p, log.clips)
	}
}
