package play

import (
	"testing"

	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/platform/input"
)

func recorded(n int) *recording {
	h := newHistory([]byte("scene"), "test", 0)
	var in input.State
	tm := clock.NewTime(clock.Config{})
	for range n {
		h.add(1.0/60, tm, stepNone, &in)
	}
	return h
}

func TestEditAtCursorSurvivesResume(t *testing.T) {
	h := recorded(600)
	h.cutAt(200, "edit")
	h.truncate(200)
	if h.usable() != 200 || h.why != "edit" {
		t.Fatalf("usable %d, why %q; want 200 and the edit", h.usable(), h.why)
	}
	var in input.State
	if h.add(1.0/60, clock.NewTime(clock.Config{}), stepNone, &in) {
		t.Fatal("a frame after the edit was recorded")
	}
}

func TestHitstopHistoryBudgetAndBranch(t *testing.T) {
	tm := clock.NewTime(clock.Config{})
	var in input.State
	h := recorded(1)
	initial := h.bytes
	token := tm.RequestHitstop("combat", 0, 5)
	h.limit = h.bytes + frameSize + hitSize + len("combat") - 1
	if h.add(.01, tm, stepNone, &in) || len(h.hitstops) != 0 || h.bytes != initial || len(h.frames) != 1 {
		t.Fatal("over-budget hitstop partially recorded")
	}
	h = recorded(1)
	for range 2 {
		if !h.add(.01, tm, stepNone, &in) {
			t.Fatal("hitstop frame was not recorded")
		}
	}
	if h.bytes != initial+2*frameSize+hitSize+len("combat") {
		t.Fatal("repeated hitstop charged more than once")
	}
	if !tm.ReleaseHitstop(token) || !h.add(.01, tm, stepNone, &in) {
		t.Fatal("release not recorded")
	}
	h.truncate(2)
	if len(h.hitstops) != 1 || h.hitBytes != hitSize+len("combat") || h.bytes != initial+frameSize+h.hitBytes {
		t.Fatal("discarded branch still charged")
	}
	h.truncate(1)
	if h.hitBytes != 0 || h.bytes != initial || len(h.hitstops) != 0 {
		t.Fatal("stale hitstop after truncation")
	}
}

func TestRecordedResultsFollowHistoryBudgetAndBranch(t *testing.T) {
	h := recorded(1)
	baseline := h.bytes
	h.appendExternals([]engine.ExternalResult{{Key: "x", Value: 2}}, nil)
	if h.bytes != baseline+externalSize+1 {
		t.Fatal(h.bytes)
	}
	tm := clock.NewTime(clock.Config{})
	in := new(input.State)
	h.add(.01, tm, stepNone, in)
	h.limit = h.bytes + externalSize + 1
	h.appendExternals([]engine.ExternalResult{{Key: "too long"}}, nil)
	if h.usable() != 1 || len(h.externals) != 1 {
		t.Fatal(h.usable(), h.externals)
	}
	h.truncate(0)
	if h.bytes != len(h.data) || h.externalBytes != 0 || len(h.externals) != 0 {
		t.Fatal(h.bytes, h.externalBytes)
	}
}
