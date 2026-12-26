package narrative

import (
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/animation/anim"
)

type clipBank struct{ clip *anim.Clip }

func (b clipBank) Anim(ids.AssetID) ([]byte, bool)     { return anim.Marshal(b.clip), true }
func (b clipBank) Sequence(ids.AssetID) ([]byte, bool) { return nil, false }

func TestAnimationSplitAndScrub(t *testing.T) {
	const source = `sequence version=1 {duration=141120000 fps=60 role id="pilot" {kind="actor"}
 track id="body" {kind="animClip" role="pilot" property="motion"
 clip id="first" {start=0 end=70560000 asset=asset("15d10000000000000000000000000005") events="all"}
 clip id="second" {start=70560000 end=141120000 in=70560000 asset=asset("15d10000000000000000000000000005") events="all"}
 }
 }`
	doc, err := sequence.Parse([]byte(source), "split")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = sequence.Parse([]byte(strings.Replace(source, `events="all"`, `events="unknown"`, 1)), "bad"); err == nil {
		t.Fatal("unknown mode")
	}
	base, err := sequence.Decode(doc.Binary(), "film")
	if err != nil {
		t.Fatal(err)
	}
	facts := &scriptFacts{}
	id := sequence.Identity{Story: "story", Quest: "intro", Attempt: "one", Run: "scene"}
	if _, err = base.New(id, 1, facts); err == nil {
		t.Fatal("unlinked playback")
	}
	if _, err = LinkSequence(base, ids.AssetID{Lo: 10}, nil); err == nil {
		t.Fatal("missing animation source")
	}
	src := clipBank{&anim.Clip{Length: 1, Loop: anim.LoopRepeat, Events: []anim.Event{
		{T: 0, Name: "Begin", Mode: anim.EventPresentation},
		{T: .125, Name: "Preview", Mode: anim.EventPreview},
		{T: .5, Name: "Hit", Payload: 3.5},
		{T: 1, Name: "End"},
	}}}
	link := func() *sequence.Program {
		t.Helper()
		p, err := LinkSequence(base, ids.AssetID{Lo: 10}, src)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := link()
	r, err := p.New(id, 1, facts)
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []media.Tick{0, media.Second * 3 / 2, media.Second / 2, 0} {
		p.Evaluate(nil, at)
	}
	out, err := r.Advance(media.Second)
	if err != nil {
		t.Fatal(err)
	}
	saved := r.Snapshot()
	r, err = p.Restore(saved, 2, facts)
	if err != nil {
		t.Fatal(err)
	}
	rest, err := r.Advance(media.Second)
	if err != nil || !rest.Finished {
		t.Fatal(rest, err)
	}
	var cues []string
	for _, e := range append(out.Signals, rest.Signals...) {
		if e.Actor != "pilot" || e.Presentation != (e.Target == "Begin") || e.Target == "Hit" && e.Value.Float != 3.5 {
			t.Fatal(e)
		}
		cues = append(cues, e.Target)
	}
	if !slices.Equal(cues, []string{"Begin", "Hit", "End", "Begin", "Hit", "End"}) {
		t.Fatal(cues)
	}
	src.clip.Events[2].T = .75
	moved := link()
	if p.Revision() == moved.Revision() {
		t.Fatal("event move did not invalidate timeline")
	}
	if _, err = moved.Restore(saved, 3, facts); err == nil {
		t.Fatal("restored incompatible event cursor")
	}
	r, err = moved.New(id, 1, facts)
	if err != nil {
		t.Fatal(err)
	}
	next, err := r.Advance(media.Second)
	if err != nil || len(next.Signals) < 2 || next.Signals[1].At != 3*media.Second/4 {
		t.Fatal(next, err)
	}
	if out, err := r.Skip(); err != nil || !out.Finished || len(out.Signals) > 0 {
		t.Fatal(out, err)
	}
}
