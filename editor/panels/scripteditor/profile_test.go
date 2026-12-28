package scripteditor

import (
	"testing"
	"time"

	"go.akarpov.ru/aego/core/trace"
)

func TestLineTimingsFollowFrozenSource(t *testing.T) {
	var now time.Duration
	c := trace.NewCalls(4, func() time.Duration { return now })
	c.Context.Generation = 4
	a := trace.Call{Resumed: true, MatchedYield: true, Suspended: time.Second, File: "scripts/a.aes", Line: 2, SourceHash: [32]byte{1}}
	b := a
	b.Host = true
	b.Resumed, b.MatchedYield, b.Suspended = false, false, 0
	c.Begin(a, 10)
	now += 2
	c.Begin(b, 8)
	now += 5
	c.End(7, false)
	now += 3
	c.End(6, false)
	c.Begin(a, 5)
	now += time.Hour
	c.End(0, true)
	var v codeProfile
	if got := v.lines(c, 4, a.File, a.SourceHash)[2]; got.count != 2 || got.host != 5 || got.self != 10 || got.waits.Resumes != 1 || got.waits.Suspended != time.Second {
		t.Fatal(got)
	}
	if len(v.lines(c, 4, a.File, [32]byte{2})) != 0 || len(v.lines(c, 3, a.File, a.SourceHash)) != 0 || len(v.lines(c, 4, "b", a.SourceHash)) != 0 {
		t.Fatal("timing shown on another source")
	}
	if got := v.lines(c, 4, a.File, a.SourceHash)[2]; got.self != 10 {
		t.Fatal("lost timing on undo", got)
	}
	if n := testing.AllocsPerRun(100, func() { v.lines(c, 4, a.File, a.SourceHash) }); n != 0 {
		t.Fatalf("%g allocs in warm code view", n)
	}
}
