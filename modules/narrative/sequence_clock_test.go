package narrative

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/sequence"
)

const stoppedMovie = `sequence version=1 {
 clock="unscaled" duration=70560000 fps=60
 marker id="pay" {at=3528000 kind="add" target="coins" value=5 group="reward" scope="attempt"}
 marker id="chime" {at=5292000 kind="signal" target="chime"}
}`

func TestSequencePendingFixed(t *testing.T) {
	s, h, f := fixtureFromSource(t, stoppedMovie)
	id, err := s.PlaySequence(h, ids.AssetID{Lo: 4}, "gate", "first", nil)
	if err != nil {
		t.Fatal(err)
	}
	slot := func() *performanceSlot { return s.showing(h, id) }
	tm := s.world.Time
	frame := func(dt float64) {
		plan := tm.Begin(dt)
		displaySystem{}.Run(&engine.Context{Time: tm, World: s.world, Unscaled: tm.Span(clock.Real).Delta})
		for range plan.Steps {
			tm.BeginTick()
			s.stepSequences(tm.FixedDelta())
		}
		tm.FinishTicks(plan.Steps)
	}
	tm.SetScale(0)
	frame(30)
	for range 120 {
		frame(1.0 / 60)
	}
	if !slot().run.PendingTick() || slot().run.Snapshot().Cursor != 50*media.Millisecond || slot().debt != 0 || f.paid != 0 {
		t.Fatal("unscaled crossed a gameplay boundary")
	}
	saved := saveMovie(t, s)
	digest := movieDigest(s)
	if err := loadMovie(s, saved); err != nil || !slot().run.PendingTick() || digest != movieDigest(s) {
		t.Fatal("pending lost", err)
	}
	tm.SetScale(1)
	frame(1.0 / 60)
	st := slot().run.Snapshot()
	if st.Cursor != media.Second/15 || f.paid != 1 || st.Next != 1 || slot().run.PendingTick() {
		t.Fatal("pending", st, f.paid)
	}
	frame(1.0 / 60)
	if slot().run.Snapshot().Next != 2 || f.paid != 1 {
		t.Fatal("late delivery")
	}
}

func TestSequenceClockDocument(t *testing.T) {
	parse := func(mode string) *sequence.Program {
		src := strings.Replace(stoppedMovie, `clock="unscaled"`, mode, 1)
		doc, err := sequence.Parse([]byte(src), "clock")
		if err != nil {
			t.Fatal(err)
		}
		p, err := sequence.Decode(doc.Binary(), "compiled")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	game := parse("")
	unscaled := parse(`clock="unscaled"`)
	if game.Unscaled() || !unscaled.Unscaled() || game.Revision() != parse(`clock="game"`).Revision() || game.Revision() == unscaled.Revision() {
		t.Fatal("clock not part of timeline identity")
	}
	for _, v := range []string{`"wall"`, `""`, "true", "1"} {
		if _, err := sequence.Parse([]byte(strings.Replace(stoppedMovie, `"unscaled"`, v, 1)), "bad"); err == nil {
			t.Fatal("accepted", v)
		}
	}
}
