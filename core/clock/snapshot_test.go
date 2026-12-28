package clock

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestClockPortableBoundary(t *testing.T) {
	a := NewTime(Config{})
	advance := func(c *Time, dt float64) {
		for range c.Begin(dt).Steps {
			c.BeginTick()
		}
		c.FinishTicks(c.executedSteps)
	}
	advance(a, 1.0/42)
	a.SetScale(1.5)
	a.RequestHitstop("босс", .125, .35)
	pause := a.AcquirePause()
	a.StepFixed()
	raw, err := a.SnapshotBytes()
	if err != nil {
		t.Fatal(err)
	}
	b := NewTime(Config{})
	before := *b
	commit, err := b.PrepareRestore(raw)
	if err != nil || *b != before {
		t.Fatal(err)
	}
	clear(raw)
	commit()
	if *a != *b {
		t.Fatal("restored state differs")
	}
	for i := range 240 {
		if i == 2 {
			a.ReleasePause(pause)
			b.ReleasePause(pause)
		}
		for _, c := range []*Time{a, b} {
			advance(c, 1.0/93)
		}
		if *a != *b {
			t.Fatal("clock divergence", i)
		}
	}
	raw, err = a.SnapshotBytes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewTime(Config{MaxFixedSteps: 10}).PrepareRestore(raw); err == nil {
		t.Fatal("different tick profile")
	}
	for _, bad := range [][]byte{raw[:len(raw)-1], append(slices.Clone(raw), 1), bytes.Repeat([]byte{255}, len(raw))} {
		if _, err := b.PrepareRestore(bad); err == nil || *a != *b {
			t.Fatal("accepted corrupt clock")
		}
	}
	a.RequestHitstop(strings.Repeat("x", maxClockOwner+1), 0, 1)
	if _, err := a.SnapshotBytes(); err == nil {
		t.Fatal("unbounded owner")
	}
	a.ClearHitstops()
	a.acc = math.NaN()
	if _, err := a.SnapshotBytes(); err == nil {
		t.Fatal("non-finite clock")
	}
}
